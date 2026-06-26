package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"miwifi-tools/internal/collector"
	"miwifi-tools/internal/miwifi"
	"miwifi-tools/internal/store"
)

const version = "0.1.0-dev"

func main() {
	var (
		showVersion = flag.Bool("version", false, "打印版本并退出")
		ip          = flag.String("ip", "192.168.31.1", "路由器地址")
		password    = flag.String("password", "", "管理密码(也可用环境变量 MIWIFI_PASSWORD,留空则交互式输入)")
		dump        = flag.Bool("dump", false, "登录并打印一次快照后退出")
		rawPath     = flag.String("raw", "", "调试:登录后透传请求该接口路径(如 misystem/status)并打印原始返回")
	)
	record := flag.Bool("record", false, "持续采集并记录到本地数据库")
	dbPath := flag.String("db", "miwifi.db", "SQLite 数据库路径")
	interval := flag.Duration("interval", 2*time.Second, "轮询间隔")
	devInterval := flag.Duration("device-interval", 5*time.Second, "每设备持久化最小间隔")
	retentionDays := flag.Int("retention-days", 7, "历史保留天数")
	flag.Parse()

	if *showVersion {
		fmt.Println("miwifi-dashboard", version)
		return
	}

	if *dump || *rawPath != "" {
		runDump(*ip, resolvePassword(*password), *rawPath)
		return
	}
	if *record {
		runRecord(*ip, resolvePassword(*password), *dbPath, *interval, *devInterval, *retentionDays)
		return
	}
	fmt.Println("miwifi-dashboard", version, "- 用 --dump 打印快照,或 --record 记库(见后续任务)")
}

// resolvePassword 取密码:参数 > 环境变量 > 交互式输入。绝不写盘。
func resolvePassword(flagPwd string) string {
	if flagPwd != "" {
		return flagPwd
	}
	if env := os.Getenv("MIWIFI_PASSWORD"); env != "" {
		return env
	}
	fmt.Print("路由器管理密码: ")
	r := bufio.NewReader(os.Stdin)
	line, err := r.ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(os.Stderr, "读取密码失败:", err)
		os.Exit(1)
	}
	return strings.TrimSpace(line)
}

func runDump(ip, password, rawPath string) {
	base := ip
	if !strings.HasPrefix(base, "http") {
		base = "http://" + base
	}
	c := miwifi.NewClient(base)
	if err := c.Login(password); err != nil {
		fmt.Fprintln(os.Stderr, "登录失败:", err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "登录成功 ✅")

	if rawPath != "" {
		body, err := c.Raw(rawPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "请求失败:", err)
			os.Exit(1)
		}
		os.Stdout.Write(body)
		fmt.Println()
		return
	}

	snap, err := c.Status()
	if err != nil {
		fmt.Fprintln(os.Stderr, "取状态失败:", err)
		os.Exit(1)
	}
	infos, err := c.DeviceList()
	if err != nil {
		fmt.Fprintln(os.Stderr, "取设备列表失败(可忽略,名称将缺失):", err)
	}
	names := map[string]string{}
	for _, di := range infos {
		names[di.MAC] = di.Name
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	out := map[string]any{
		"router":  snap.Router,
		"devices": withNames(snap.Devices, names),
	}
	enc.Encode(out)
}

func withNames(devs []miwifi.DeviceMetric, names map[string]string) []map[string]any {
	res := make([]map[string]any, 0, len(devs))
	for _, d := range devs {
		res = append(res, map[string]any{
			"mac": d.MAC, "name": names[d.MAC],
			"up": d.Up, "down": d.Down,
		})
	}
	return res
}

func runRecord(ip, password, dbPath string, interval, devInterval time.Duration, retentionDays int) {
	base := ip
	if !strings.HasPrefix(base, "http") {
		base = "http://" + base
	}
	c := miwifi.NewClient(base)
	if err := c.Login(password); err != nil {
		fmt.Fprintln(os.Stderr, "登录失败:", err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "登录成功 ✅,开始采集。Ctrl+C 停止。")

	db, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打开数据库失败:", err)
		os.Exit(1)
	}
	defer db.Close()

	col := collector.New(c, db, collector.Config{Interval: interval, DevicePersist: devInterval})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 保留清理:每小时删一次过期数据。
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				cutoff := time.Now().Unix() - int64(retentionDays)*86400
				if n, err := db.Prune(cutoff); err == nil && n > 0 {
					fmt.Fprintf(os.Stderr, "已清理 %d 条过期记录\n", n)
				}
			}
		}
	}()

	// 每次成功采集打一行进度,方便真机观察。
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if s := col.Latest(); s != nil {
					fmt.Fprintf(os.Stderr, "\rCPU %.0f%% 内存 %.0f%% WAN↓%d ↑%d B/s 设备 %d   ",
						s.Router.CPUPct, s.Router.MemPct, s.Router.WANDown, s.Router.WANUp, len(s.Devices))
				}
			}
		}
	}()

	col.Run(ctx, func() int64 { return time.Now().Unix() })
	fmt.Fprintln(os.Stderr, "\n已停止。")
}
