# 小米万兆路由器监控 — 计划一:后端数据管道 + 验证 CLI 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 用 Go 实现可在真机上验证的后端数据管道——登录初代小米万兆路由器、解析 CPU/内存/温度/WAN/每设备速度、存入 SQLite 并按 7 天保留;通过 `--dump` / `--record` 两个 CLI 模式在真机上证伪并记录历史。

**Architecture:** 单 Go module。`internal/miwifi` 负责登录算法 + HTTP 客户端 + 接口解析;`internal/store` 负责纯 Go SQLite 时序存储与保留;`internal/collector` 负责后台轮询循环;`cmd/miwifi-dashboard` 提供 `--dump`(打印一次快照)和 `--record`(持续记库)两个验证入口。计划二会在此之上加 Web 服务与前端。

**Tech Stack:** Go 1.22,纯 Go SQLite `modernc.org/sqlite`,标准库(`crypto/sha1`、`crypto/sha256`、`net/http`、`encoding/json`、`database/sql`)。无 cgo。

## Global Constraints

- 语言:Go 1.22+,**CGO_ENABLED=0**(保证从 macOS 交叉编译到 Windows)。
- 唯一第三方依赖:`modernc.org/sqlite`(纯 Go)。其余只用标准库。
- 目标设备:初代小米万兆路由器,后台 `192.168.31.1`,默认账号 `admin`。
- 密码只在内存中传递,**绝不写盘**(本计划的 CLI 仅从 `--password` 参数 / `MIWIFI_PASSWORD` 环境变量 / 交互式 stdin 读取一次)。
- 数值字段:MiWiFi API 大量字段是**字符串形式的数字**,解析层必须容错转换;缺失字段不得 panic,温度等型号相关字段缺失时置 `nil`/`NULL`,**不伪造数值**。
- 模块路径:`miwifi-tools`(本地模块,无需远程)。
- 所有解析器以"代表性样例 JSON"为 fixture 先写测试;真机字段差异通过 `--dump` 输出与(计划二的)调试面板收敛——fixture 与解析器届时按真机返回校正。

---

## 前置:开发环境装 Go

本仓库的执行环境是 macOS。第一步装 Go 工具链:

```bash
brew install go || (echo "用官方包安装: https://go.dev/dl/" && exit 1)
go version   # 期望 go1.22 或更高
```

---

## 文件结构

```
go.mod                                  模块定义 + 依赖
cmd/miwifi-dashboard/main.go            CLI 入口:--dump / --record 标志解析与装配
internal/miwifi/types.go                共享结构体:RouterMetrics / DeviceMetric / Snapshot / DeviceInfo
internal/miwifi/login.go                登录算法纯函数:BuildNonce / HashPassword
internal/miwifi/login_test.go
internal/miwifi/status.go               解析 misystem/status → Snapshot
internal/miwifi/status_test.go
internal/miwifi/devices.go              解析 devicelist → []DeviceInfo
internal/miwifi/devices_test.go
internal/miwifi/client.go               带认证的 HTTP 客户端:Login/Get/Status/DeviceList/Raw + 自动重登
internal/miwifi/client_test.go
internal/miwifi/testdata/status.json    代表性样例(状态接口)
internal/miwifi/testdata/devicelist.json 代表性样例(设备列表接口)
internal/store/store.go                 打开 DB + 建表 + 写入 + 设备 upsert + 保留清理
internal/store/store_test.go
internal/store/query.go                 历史查询 + 设备列表读取
internal/store/query_test.go
internal/collector/collector.go         后台轮询循环 + 内存最新快照 + 退避重连
internal/collector/collector_test.go
```

---

## Task 1: 模块脚手架 + 冒烟编译

**Files:**
- Create: `go.mod`
- Create: `cmd/miwifi-dashboard/main.go`
- Create: `.gitignore`

**Interfaces:**
- Produces: 可编译运行的二进制,`--version` 打印版本。

- [ ] **Step 1: 确认 Go 已安装**

Run: `go version`
Expected: 输出 `go version go1.22...`(或更高)。若未安装,先执行"前置"一节。

- [ ] **Step 2: 初始化模块**

```bash
cd /Users/bianzhiwen/projects/miwifi-tools
go mod init miwifi-tools
```

- [ ] **Step 3: 写 `.gitignore`**

```
/miwifi-dashboard
/miwifi-dashboard.exe
*.db
*.db-journal
/dist/
```

- [ ] **Step 4: 写最小入口 `cmd/miwifi-dashboard/main.go`**

```go
package main

import (
	"flag"
	"fmt"
)

const version = "0.1.0-dev"

func main() {
	showVersion := flag.Bool("version", false, "打印版本并退出")
	flag.Parse()
	if *showVersion {
		fmt.Println("miwifi-dashboard", version)
		return
	}
	fmt.Println("miwifi-dashboard", version, "- 用 --dump 或 --record(见后续任务)")
}
```

- [ ] **Step 5: 冒烟测试编译与运行**

Run: `go build ./... && go run ./cmd/miwifi-dashboard --version`
Expected: 打印 `miwifi-dashboard 0.1.0-dev`,无编译错误。

- [ ] **Step 6: Commit**

```bash
git add go.mod cmd/miwifi-dashboard/main.go .gitignore
git commit -m "🚀 初始化 Go 模块与 CLI 脚手架"
```

---

## Task 2: 登录算法(纯函数)

构造 nonce 与密码哈希。这是登录的可单测部分(HTTP 部分在 Task 5)。

**Files:**
- Create: `internal/miwifi/login.go`
- Test: `internal/miwifi/login_test.go`

**Interfaces:**
- Produces:
  - `func BuildNonce(mac string, ts int64, rnd int) string` — 返回 `"0_" + mac + "_" + ts + "_" + rnd`。
  - `func HashPassword(plain, key, nonce string, algo HashAlgo) string` — 返回 `algo(nonce + algo(plain + key))` 的小写 hex。
  - `type HashAlgo int`,常量 `SHA1`、`SHA256`。

- [ ] **Step 1: 写失败测试 `internal/miwifi/login_test.go`**

```go
package miwifi

import "testing"

func TestBuildNonce(t *testing.T) {
	got := BuildNonce("aa:bb:cc:dd:ee:ff", 1700000000, 1234)
	want := "0_aa:bb:cc:dd:ee:ff_1700000000_1234"
	if got != want {
		t.Fatalf("BuildNonce = %q, want %q", got, want)
	}
}

// 用著名 SHA1 向量锁定 hex 编码格式:sha1("abc") = a9993e36...
func TestHashAlgoSHA1Anchor(t *testing.T) {
	got := sha1hex("abc")
	want := "a9993e364706816aba3e25717850c26c9cd0d89d"
	if got != want {
		t.Fatalf("sha1hex(abc) = %q, want %q", got, want)
	}
}

// 验证两段哈希的组合顺序:外层(nonce + 内层(plain+key))
func TestHashPasswordComposition(t *testing.T) {
	plain, key, nonce := "secret", "thekey", "0_mac_1_2"
	inner := sha1hex(plain + key)
	want := sha1hex(nonce + inner)
	got := HashPassword(plain, key, nonce, SHA1)
	if got != want {
		t.Fatalf("HashPassword = %q, want %q", got, want)
	}
	if len(got) != 40 {
		t.Fatalf("SHA1 hex 长度应为 40, 实际 %d", len(got))
	}
}

func TestHashPasswordSHA256Length(t *testing.T) {
	got := HashPassword("secret", "thekey", "0_mac_1_2", SHA256)
	if len(got) != 64 {
		t.Fatalf("SHA256 hex 长度应为 64, 实际 %d", len(got))
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/miwifi/ -run 'Login|Nonce|Hash' -v`
Expected: 编译失败 / `undefined: BuildNonce`。

- [ ] **Step 3: 实现 `internal/miwifi/login.go`**

```go
package miwifi

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

// HashAlgo 选择密码哈希算法。初代小米万兆路由器实际用哪种需真机确认,
// 默认 SHA1(多数 MiWiFi 固件),必要时切 SHA256。
type HashAlgo int

const (
	SHA1 HashAlgo = iota
	SHA256
)

func sha1hex(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func hashOf(s string, algo HashAlgo) string {
	if algo == SHA256 {
		return sha256hex(s)
	}
	return sha1hex(s)
}

// BuildNonce 构造 MiWiFi 登录 nonce: type_deviceId_time_random,type 固定 0。
func BuildNonce(mac string, ts int64, rnd int) string {
	return "0_" + mac + "_" + strconv.FormatInt(ts, 10) + "_" + strconv.Itoa(rnd)
}

// HashPassword 计算 MiWiFi 登录密码: algo(nonce + algo(plain + key))。
func HashPassword(plain, key, nonce string, algo HashAlgo) string {
	inner := hashOf(plain+key, algo)
	return hashOf(nonce+inner, algo)
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/miwifi/ -run 'Login|Nonce|Hash' -v`
Expected: PASS(4 个用例全过)。

- [ ] **Step 5: Commit**

```bash
git add internal/miwifi/login.go internal/miwifi/login_test.go
git commit -m "🔐 实现 MiWiFi 登录 nonce 与密码哈希算法"
```

---

## Task 3: 状态接口解析 + 共享类型

解析 `misystem/status` 的代表性样例为 `Snapshot`。处理"字符串数字"与缺失字段。

**Files:**
- Create: `internal/miwifi/types.go`
- Create: `internal/miwifi/status.go`
- Create: `internal/miwifi/testdata/status.json`
- Test: `internal/miwifi/status_test.go`

**Interfaces:**
- Produces:
  - 类型 `RouterMetrics`、`DeviceMetric`、`Snapshot`、`DeviceInfo`(见下)。
  - `func ParseStatus(raw []byte) (*Snapshot, error)`。

- [ ] **Step 1: 写共享类型 `internal/miwifi/types.go`**

```go
package miwifi

// RouterMetrics 是一次采样的路由器级指标。
type RouterMetrics struct {
	TS       int64    `json:"ts"`        // unix 秒
	CPUPct   float64  `json:"cpu_pct"`   // 0-100
	CPULoad  float64  `json:"cpu_load"`  // 原始 load(0-1)
	MemUsed  int64    `json:"mem_used"`  // 字节
	MemTotal int64    `json:"mem_total"` // 字节
	MemPct   float64  `json:"mem_pct"`   // 0-100
	Temp     *float64 `json:"temp"`      // nil = 型号未提供
	WANUp    int64    `json:"wan_up"`    // 字节/秒
	WANDown  int64    `json:"wan_down"`  // 字节/秒
	DevCount int      `json:"dev_count"`
	Uptime   int64    `json:"uptime"` // 秒
}

// DeviceMetric 是一次采样里某设备的速度。
type DeviceMetric struct {
	TS        int64  `json:"ts"`
	MAC       string `json:"mac"`
	Up        int64  `json:"up"`         // 字节/秒
	Down      int64  `json:"down"`       // 字节/秒
	UpTotal   int64  `json:"up_total"`   // 累计字节(API 提供则填,否则 0)
	DownTotal int64  `json:"down_total"`
}

// Snapshot 是一次轮询得到的完整快照。
type Snapshot struct {
	Router  RouterMetrics  `json:"router"`
	Devices []DeviceMetric `json:"devices"`
}

// DeviceInfo 是设备的静态信息(名称/IP),来自设备列表接口。
type DeviceInfo struct {
	MAC  string `json:"mac"`
	Name string `json:"name"`
	IP   string `json:"ip"`
}
```

- [ ] **Step 2: 写代表性样例 `internal/miwifi/testdata/status.json`**

> 这是按 MiWiFi `misystem/status` 通用结构构造的代表性样例;真机字段差异在 Task 6 用 `--dump` 校正。注意数字多为字符串。

```json
{
  "code": 0,
  "upspeed": "102400",
  "downspeed": "2048000",
  "temperature": 52,
  "upTime": "123456.78",
  "cpu": { "core": 4, "load": 0.18 },
  "mem": { "total": "1048576", "usage": 0.42 },
  "count": { "all": 12, "online": 8 },
  "dev": [
    { "mac": "AA:BB:CC:DD:EE:01", "upspeed": "1024", "downspeed": "8192", "upload": "5000000", "download": "9000000", "online": "3600" },
    { "mac": "AA:BB:CC:DD:EE:02", "upspeed": "0", "downspeed": "0", "upload": "100", "download": "200", "online": "60" }
  ]
}
```

- [ ] **Step 3: 写失败测试 `internal/miwifi/status_test.go`**

```go
package miwifi

import (
	"os"
	"testing"
)

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("读取 fixture %s 失败: %v", name, err)
	}
	return b
}

func TestParseStatus(t *testing.T) {
	snap, err := ParseStatus(loadFixture(t, "status.json"))
	if err != nil {
		t.Fatalf("ParseStatus 报错: %v", err)
	}
	r := snap.Router
	if r.CPULoad != 0.18 {
		t.Errorf("CPULoad = %v, want 0.18", r.CPULoad)
	}
	if r.CPUPct != 18 {
		t.Errorf("CPUPct = %v, want 18", r.CPUPct)
	}
	if r.MemTotal != 1048576 {
		t.Errorf("MemTotal = %v, want 1048576", r.MemTotal)
	}
	if r.MemUsed != int64(1048576*0.42) {
		t.Errorf("MemUsed = %v, want %v", r.MemUsed, int64(1048576*0.42))
	}
	if r.Temp == nil || *r.Temp != 52 {
		t.Errorf("Temp = %v, want 52", r.Temp)
	}
	if r.WANUp != 102400 || r.WANDown != 2048000 {
		t.Errorf("WAN up/down = %v/%v, want 102400/2048000", r.WANUp, r.WANDown)
	}
	if r.DevCount != 8 {
		t.Errorf("DevCount = %v, want 8", r.DevCount)
	}
	if r.Uptime != 123456 {
		t.Errorf("Uptime = %v, want 123456", r.Uptime)
	}
	if len(snap.Devices) != 2 {
		t.Fatalf("Devices 数 = %v, want 2", len(snap.Devices))
	}
	d0 := snap.Devices[0]
	if d0.MAC != "AA:BB:CC:DD:EE:01" || d0.Up != 1024 || d0.Down != 8192 {
		t.Errorf("dev0 = %+v, 不符预期", d0)
	}
}

// 温度缺失时应为 nil,不报错。
func TestParseStatusNoTemp(t *testing.T) {
	raw := []byte(`{"code":0,"upspeed":"0","downspeed":"0","cpu":{"load":0.1},"mem":{"total":"100","usage":0.5},"count":{"online":1},"dev":[]}`)
	snap, err := ParseStatus(raw)
	if err != nil {
		t.Fatalf("报错: %v", err)
	}
	if snap.Router.Temp != nil {
		t.Errorf("Temp 应为 nil, 实际 %v", *snap.Router.Temp)
	}
}
```

- [ ] **Step 4: 运行测试确认失败**

Run: `go test ./internal/miwifi/ -run ParseStatus -v`
Expected: `undefined: ParseStatus`。

- [ ] **Step 5: 实现 `internal/miwifi/status.go`**

```go
package miwifi

import (
	"encoding/json"
	"strconv"
)

// flexInt 兼容 JSON 里数字或字符串形式的整数。
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := string(b)
	if len(s) >= 2 && s[0] == '"' {
		s = s[1 : len(s)-1]
	}
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	// 可能是 "123" 或 "123.45";取整数部分。
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*f = 0
		return nil // 容错:无法解析按 0,不打断整次解析
	}
	*f = flexInt(int64(v))
	return nil
}

type rawStatus struct {
	UpSpeed     flexInt  `json:"upspeed"`
	DownSpeed   flexInt  `json:"downspeed"`
	Temperature *float64 `json:"temperature"`
	UpTime      flexInt  `json:"upTime"`
	CPU         struct {
		Load float64 `json:"load"`
	} `json:"cpu"`
	Mem struct {
		Total flexInt `json:"total"`
		Usage float64 `json:"usage"`
	} `json:"mem"`
	Count struct {
		Online int `json:"online"`
	} `json:"count"`
	Dev []struct {
		MAC       string  `json:"mac"`
		UpSpeed   flexInt `json:"upspeed"`
		DownSpeed flexInt `json:"downspeed"`
		Upload    flexInt `json:"upload"`
		Download  flexInt `json:"download"`
	} `json:"dev"`
}

// ParseStatus 解析 misystem/status 返回为 Snapshot(不含时间戳,由调用方盖戳)。
func ParseStatus(raw []byte) (*Snapshot, error) {
	var rs rawStatus
	if err := json.Unmarshal(raw, &rs); err != nil {
		return nil, err
	}
	r := RouterMetrics{
		CPULoad:  rs.CPU.Load,
		CPUPct:   rs.CPU.Load * 100,
		MemTotal: int64(rs.Mem.Total),
		MemUsed:  int64(float64(rs.Mem.Total) * rs.Mem.Usage),
		MemPct:   rs.Mem.Usage * 100,
		Temp:     rs.Temperature,
		WANUp:    int64(rs.UpSpeed),
		WANDown:  int64(rs.DownSpeed),
		DevCount: rs.Count.Online,
		Uptime:   int64(rs.UpTime),
	}
	devs := make([]DeviceMetric, 0, len(rs.Dev))
	for _, d := range rs.Dev {
		devs = append(devs, DeviceMetric{
			MAC:       d.MAC,
			Up:        int64(d.UpSpeed),
			Down:      int64(d.DownSpeed),
			UpTotal:   int64(d.Upload),
			DownTotal: int64(d.Download),
		})
	}
	return &Snapshot{Router: r, Devices: devs}, nil
}
```

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./internal/miwifi/ -run ParseStatus -v`
Expected: PASS(2 个用例)。

- [ ] **Step 7: Commit**

```bash
git add internal/miwifi/types.go internal/miwifi/status.go internal/miwifi/status_test.go internal/miwifi/testdata/status.json
git commit -m "📊 实现 misystem/status 解析与共享类型"
```

---

## Task 4: 设备列表解析(MAC→名称/IP)

**Files:**
- Create: `internal/miwifi/devices.go`
- Create: `internal/miwifi/testdata/devicelist.json`
- Test: `internal/miwifi/devices_test.go`

**Interfaces:**
- Produces: `func ParseDeviceList(raw []byte) ([]DeviceInfo, error)`。

- [ ] **Step 1: 写代表性样例 `internal/miwifi/testdata/devicelist.json`**

```json
{
  "code": 0,
  "list": [
    { "mac": "AA:BB:CC:DD:EE:01", "name": "我的手机", "ip": [{ "ip": "192.168.31.20" }] },
    { "mac": "AA:BB:CC:DD:EE:02", "name": "笔记本", "ip": [{ "ip": "192.168.31.21" }] }
  ]
}
```

- [ ] **Step 2: 写失败测试 `internal/miwifi/devices_test.go`**

```go
package miwifi

import "testing"

func TestParseDeviceList(t *testing.T) {
	infos, err := ParseDeviceList(loadFixture(t, "devicelist.json"))
	if err != nil {
		t.Fatalf("报错: %v", err)
	}
	if len(infos) != 2 {
		t.Fatalf("设备数 = %d, want 2", len(infos))
	}
	if infos[0].MAC != "AA:BB:CC:DD:EE:01" || infos[0].Name != "我的手机" || infos[0].IP != "192.168.31.20" {
		t.Errorf("info0 = %+v, 不符预期", infos[0])
	}
}

// 假路由器测试需要的导入说明:client_test.go 与本文件同属 miwifi 包,
// loadFixture 定义在 status_test.go,可直接复用。

// IP 列表为空时不 panic,IP 置空串。
func TestParseDeviceListNoIP(t *testing.T) {
	raw := []byte(`{"code":0,"list":[{"mac":"X","name":"无IP设备","ip":[]}]}`)
	infos, err := ParseDeviceList(raw)
	if err != nil {
		t.Fatalf("报错: %v", err)
	}
	if len(infos) != 1 || infos[0].IP != "" {
		t.Errorf("应得 1 个空 IP 设备, 实际 %+v", infos)
	}
}
```

- [ ] **Step 3: 运行测试确认失败**

Run: `go test ./internal/miwifi/ -run ParseDeviceList -v`
Expected: `undefined: ParseDeviceList`。

- [ ] **Step 4: 实现 `internal/miwifi/devices.go`**

```go
package miwifi

import "encoding/json"

type rawDeviceList struct {
	List []struct {
		MAC  string `json:"mac"`
		Name string `json:"name"`
		IP   []struct {
			IP string `json:"ip"`
		} `json:"ip"`
	} `json:"list"`
}

// ParseDeviceList 解析 misystem/devicelist 返回为 []DeviceInfo。
func ParseDeviceList(raw []byte) ([]DeviceInfo, error) {
	var rl rawDeviceList
	if err := json.Unmarshal(raw, &rl); err != nil {
		return nil, err
	}
	infos := make([]DeviceInfo, 0, len(rl.List))
	for _, d := range rl.List {
		ip := ""
		if len(d.IP) > 0 {
			ip = d.IP[0].IP
		}
		infos = append(infos, DeviceInfo{MAC: d.MAC, Name: d.Name, IP: ip})
	}
	return infos, nil
}
```

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./internal/miwifi/ -run ParseDeviceList -v`
Expected: PASS(2 个用例)。

- [ ] **Step 6: Commit**

```bash
git add internal/miwifi/devices.go internal/miwifi/devices_test.go internal/miwifi/testdata/devicelist.json
git commit -m "📇 实现设备列表解析(MAC→名称/IP)"
```

---

## Task 5: 带认证的 HTTP 客户端

登录拿 stok,带 stok 请求接口,401/认证失效时自动重登。用 `httptest` 模拟路由器做单测。

**Files:**
- Create: `internal/miwifi/client.go`
- Test: `internal/miwifi/client_test.go`

**Interfaces:**
- Consumes: `BuildNonce`、`HashPassword`、`ParseStatus`、`ParseDeviceList`、`Snapshot`、`DeviceInfo`。
- Produces:
  - `type Client struct{...}`
  - `func NewClient(baseURL string) *Client`
  - `func (c *Client) Login(password string) error`
  - `func (c *Client) Get(apiPath string) ([]byte, error)` — 请求 `<base>/cgi-bin/luci/;stok=<stok>/api/<apiPath>`,遇认证失效自动重登一次。
  - `func (c *Client) Status() (*Snapshot, error)`
  - `func (c *Client) DeviceList() ([]DeviceInfo, error)`
  - `func (c *Client) Raw(apiPath string) ([]byte, error)`(等价 Get,语义化用于调试透传)

> **真机相关(待联调)**:`fetchLoginParams` 从 `/cgi-bin/luci/web` 抓 `key` 与设备 MAC;不同固件位置不同。本任务用可注入的实现以便测试;真机字段在 Task 6 校正。

- [ ] **Step 1: 写失败测试 `internal/miwifi/client_test.go`**

```go
package miwifi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// 启一个假路由器:提供登录页(含 key/mac)、登录接口(校验后发 stok)、状态接口。
func fakeRouter(t *testing.T) *httptest.Server {
	t.Helper()
	status := string(loadFixture(t, "status.json"))
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/luci/web", func(w http.ResponseWriter, r *http.Request) {
		// 模拟登录页内嵌的 key 与 deviceId
		w.Write([]byte(`<script>var key='thekey';var deviceId='AA:BB:CC:DD:EE:FF';</script>`))
	})
	mux.HandleFunc("/cgi-bin/luci/api/xqsystem/login", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.FormValue("username") != "admin" || r.FormValue("password") == "" || r.FormValue("nonce") == "" {
			w.Write([]byte(`{"code":401,"msg":"bad login"}`))
			return
		}
		w.Write([]byte(`{"code":0,"token":"tok","url":"/cgi-bin/luci/;stok=STOK123/web/home"}`))
	})
	mux.HandleFunc("/cgi-bin/luci/;stok=STOK123/api/misystem/status", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(status))
	})
	return httptest.NewServer(mux)
}

func TestClientLoginAndStatus(t *testing.T) {
	srv := fakeRouter(t)
	defer srv.Close()

	c := NewClient(srv.URL)
	if err := c.Login("secret"); err != nil {
		t.Fatalf("Login 失败: %v", err)
	}
	if c.stok != "STOK123" {
		t.Fatalf("stok = %q, want STOK123", c.stok)
	}
	snap, err := c.Status()
	if err != nil {
		t.Fatalf("Status 失败: %v", err)
	}
	if snap.Router.CPUPct != 18 || len(snap.Devices) != 2 {
		t.Errorf("快照不符预期: %+v", snap.Router)
	}
}

func TestExtractStok(t *testing.T) {
	got := extractStok("/cgi-bin/luci/;stok=ABC456/web/home")
	if got != "ABC456" {
		t.Fatalf("extractStok = %q, want ABC456", got)
	}
}

func TestExtractLoginParams(t *testing.T) {
	html := `<script>var key='k1';var deviceId='M1';</script>`
	key, mac := extractLoginParams(html)
	if key != "k1" || mac != "M1" {
		t.Fatalf("extractLoginParams = %q,%q want k1,M1", key, mac)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/miwifi/ -run 'Client|Stok|LoginParams' -v`
Expected: `undefined: NewClient`。

- [ ] **Step 3: 实现 `internal/miwifi/client.go`**

```go
package miwifi

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Client struct {
	baseURL  string
	http     *http.Client
	stok     string
	password string // 仅内存,用于 stok 失效自动重登
	algo     HashAlgo
	nowFn    func() int64
	randFn   func() int
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 8 * time.Second},
		algo:    SHA1,
		nowFn:   func() int64 { return time.Now().Unix() },
		randFn:  func() int { return int(time.Now().UnixNano() % 10000) },
	}
}

var stokRe = regexp.MustCompile(`stok=([^/]+)`)

func extractStok(rawURL string) string {
	m := stokRe.FindStringSubmatch(rawURL)
	if len(m) == 2 {
		return m[1]
	}
	return ""
}

var keyRe = regexp.MustCompile(`key\s*[:=]\s*'([^']*)'`)
var devIDRe = regexp.MustCompile(`deviceId\s*[:=]\s*'([^']*)'`)

func extractLoginParams(html string) (key, mac string) {
	if m := keyRe.FindStringSubmatch(html); len(m) == 2 {
		key = m[1]
	}
	if m := devIDRe.FindStringSubmatch(html); len(m) == 2 {
		mac = m[1]
	}
	return
}

func (c *Client) fetchLoginParams() (key, mac string, err error) {
	resp, err := c.http.Get(c.baseURL + "/cgi-bin/luci/web")
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", err
	}
	key, mac = extractLoginParams(string(body))
	if key == "" || mac == "" {
		return "", "", fmt.Errorf("登录页未找到 key/deviceId(真机字段可能不同,需联调): %.120s", string(body))
	}
	return key, mac, nil
}

func (c *Client) Login(password string) error {
	key, mac, err := c.fetchLoginParams()
	if err != nil {
		return err
	}
	nonce := BuildNonce(mac, c.nowFn(), c.randFn())
	hashed := HashPassword(password, key, nonce, c.algo)

	form := url.Values{
		"username": {"admin"},
		"password": {hashed},
		"logtype":  {"2"},
		"nonce":    {nonce},
	}
	resp, err := c.http.PostForm(c.baseURL+"/cgi-bin/luci/api/xqsystem/login", form)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	// 响应形如 {"code":0,"url":".../;stok=XXX/..."}
	stok := extractStok(string(body))
	if stok == "" {
		return fmt.Errorf("登录失败,响应未含 stok: %s", string(body))
	}
	c.stok = stok
	c.password = password
	return nil
}

func (c *Client) endpoint(apiPath string) string {
	return fmt.Sprintf("%s/cgi-bin/luci/;stok=%s/api/%s", c.baseURL, c.stok, strings.TrimLeft(apiPath, "/"))
}

// Get 请求接口;若疑似 stok 失效(401 或返回 code=401)且有缓存密码,则重登一次重试。
func (c *Client) Get(apiPath string) ([]byte, error) {
	body, retry, err := c.doGet(apiPath)
	if err != nil {
		return nil, err
	}
	if retry && c.password != "" {
		if err := c.Login(c.password); err != nil {
			return nil, fmt.Errorf("stok 失效后重登失败: %w", err)
		}
		body, _, err = c.doGet(apiPath)
		if err != nil {
			return nil, err
		}
	}
	return body, nil
}

func (c *Client) doGet(apiPath string) (body []byte, needRelogin bool, err error) {
	resp, err := c.http.Get(c.endpoint(apiPath))
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(resp.Body)
	if err != nil {
		return nil, false, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return body, true, nil
	}
	// MiWiFi 失效常返回 {"code":401,...}
	if strings.Contains(string(body), `"code":401`) {
		return body, true, nil
	}
	return body, false, nil
}

func (c *Client) Status() (*Snapshot, error) {
	body, err := c.Get("misystem/status")
	if err != nil {
		return nil, err
	}
	return ParseStatus(body)
}

func (c *Client) DeviceList() ([]DeviceInfo, error) {
	body, err := c.Get("misystem/devicelist")
	if err != nil {
		return nil, err
	}
	return ParseDeviceList(body)
}

func (c *Client) Raw(apiPath string) ([]byte, error) {
	return c.Get(apiPath)
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/miwifi/ -run 'Client|Stok|LoginParams' -v`
Expected: PASS。

- [ ] **Step 5: 跑整个 miwifi 包测试**

Run: `go test ./internal/miwifi/ -v`
Expected: 全部 PASS。

- [ ] **Step 6: Commit**

```bash
git add internal/miwifi/client.go internal/miwifi/client_test.go
git commit -m "🌐 实现带认证与自动重登的 MiWiFi HTTP 客户端"
```

---

## Task 6: `--dump` CLI + 真机验证(关键证伪点)

接上客户端,做一个登录并打印一次快照的 CLI 模式。**这是全计划第一个真机验证点**:在你的 Windows/路由器网络里运行,核对字段是否真的对得上。

**Files:**
- Modify: `cmd/miwifi-dashboard/main.go`

**Interfaces:**
- Consumes: `miwifi.NewClient`、`Client.Login`、`Client.Status`、`Client.DeviceList`、`Client.Raw`。

- [ ] **Step 1: 重写 `cmd/miwifi-dashboard/main.go` 加入 `--dump`**

```go
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"miwifi-tools/internal/miwifi"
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
	flag.Parse()

	if *showVersion {
		fmt.Println("miwifi-dashboard", version)
		return
	}

	if *dump || *rawPath != "" {
		runDump(*ip, resolvePassword(*password), *rawPath)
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
	line, _ := r.ReadString('\n')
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
```

- [ ] **Step 2: 编译确认无误**

Run: `go build ./...`
Expected: 无错误。

- [ ] **Step 3: 【真机】在你的网络里验证 `--dump`**

> 此步**必须在能访问 `192.168.31.1` 的机器上跑**(你的 Windows,或交叉编译出 exe 后在 Windows 跑)。在 macOS 开发环境跑会因连不上路由器而登录失败,这是预期。

Windows(交叉编译):
```bash
GOOS=windows GOARCH=amd64 go build -o dist/miwifi-dashboard.exe ./cmd/miwifi-dashboard
# 拷到 Windows 后:
#   miwifi-dashboard.exe --dump      (会提示输入密码)
```
或在任意能连路由器的机器直接 `go run ./cmd/miwifi-dashboard --dump`。

Expected:打印 JSON,含 `router.cpu_pct`、`mem_pct`、`temp`(若型号提供)、`wan_up/down`、以及 `devices[]` 的名称与上下行速度。

**核对清单(这是证伪环节,逐项对照路由器后台/米家 App):**
- [ ] CPU/内存百分比是否合理?
- [ ] 温度有没有值?数值合理吗?(没有就确认该型号确实不暴露)
- [ ] WAN 上下行在跑流量时是否变化?
- [ ] 设备名是否正确映射?上下行速度是否对得上?

**若字段对不上**:用 `--raw misystem/status`(及其他猜测的接口名)打印原始返回,据此回到 Task 3/4 修正 `testdata/*.json` 与解析器,必要时在 Task 2/5 调整哈希算法(SHA1↔SHA256)或登录页 key/deviceId 的抓取正则。这一步把"代表性样例"换成"真机事实"。

- [ ] **Step 4: 把真机原始返回存为新的 fixture(若与样例不同)**

将 `--raw misystem/status > internal/miwifi/testdata/status.json` 的真机结果替换样例,重跑 `go test ./internal/miwifi/` 并修正解析器直至通过。对 `devicelist` 同理。

- [ ] **Step 5: Commit**

```bash
git add cmd/miwifi-dashboard/main.go internal/miwifi/testdata/
git commit -m "🔎 加入 --dump/--raw CLI 并以真机数据校正解析器"
```

---

## Task 7: 存储 — 建表 + 写入 + 设备 upsert

**Files:**
- Create: `internal/store/store.go`
- Test: `internal/store/store_test.go`

**Interfaces:**
- Consumes: `miwifi.RouterMetrics`、`miwifi.DeviceMetric`、`miwifi.DeviceInfo`。
- Produces:
  - `func Open(path string) (*Store, error)`(建表)
  - `func (s *Store) Close() error`
  - `func (s *Store) InsertRouter(m miwifi.RouterMetrics) error`
  - `func (s *Store) InsertDevices(ms []miwifi.DeviceMetric) error`
  - `func (s *Store) UpsertDevices(infos []miwifi.DeviceInfo, ts int64) error`

- [ ] **Step 1: 加依赖**

```bash
go get modernc.org/sqlite@latest
```

- [ ] **Step 2: 写失败测试 `internal/store/store_test.go`**

```go
package store

import (
	"testing"

	"miwifi-tools/internal/miwifi"
)

func temp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// countRows 是测试辅助;与被测同包 store,可访问未导出字段 s.db。
func (s *Store) countRows(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatalf("count %s 失败: %v", table, err)
	}
	return n
}

func TestInsertAndCountRouter(t *testing.T) {
	s := temp(t)
	temp := 52.0
	m := miwifi.RouterMetrics{TS: 1000, CPUPct: 18, MemPct: 42, Temp: &temp, WANUp: 100, WANDown: 200, DevCount: 8, Uptime: 123}
	if err := s.InsertRouter(m); err != nil {
		t.Fatalf("InsertRouter 失败: %v", err)
	}
	if n := s.countRows(t, "router_metrics"); n != 1 {
		t.Fatalf("router_metrics 行数 = %d, want 1", n)
	}
}

func TestInsertDevices(t *testing.T) {
	s := temp(t)
	ms := []miwifi.DeviceMetric{
		{TS: 1000, MAC: "A", Up: 10, Down: 20},
		{TS: 1000, MAC: "B", Up: 30, Down: 40},
	}
	if err := s.InsertDevices(ms); err != nil {
		t.Fatalf("InsertDevices 失败: %v", err)
	}
	if n := s.countRows(t, "device_metrics"); n != 2 {
		t.Fatalf("device_metrics 行数 = %d, want 2", n)
	}
}

func TestUpsertDevices(t *testing.T) {
	s := temp(t)
	if err := s.UpsertDevices([]miwifi.DeviceInfo{{MAC: "A", Name: "手机", IP: "192.168.31.20"}}, 1000); err != nil {
		t.Fatalf("UpsertDevices 失败: %v", err)
	}
	// 再次 upsert 同一 MAC 应更新而非新增
	if err := s.UpsertDevices([]miwifi.DeviceInfo{{MAC: "A", Name: "我的手机", IP: "192.168.31.20"}}, 2000); err != nil {
		t.Fatalf("二次 UpsertDevices 失败: %v", err)
	}
	if n := s.countRows(t, "devices"); n != 1 {
		t.Fatalf("devices 行数 = %d, want 1(应更新)", n)
	}
}
```

- [ ] **Step 3: 运行测试确认失败**

Run: `go test ./internal/store/ -v`
Expected: `undefined: Open`。

- [ ] **Step 4: 实现 `internal/store/store.go`**

```go
package store

import (
	"database/sql"

	"miwifi-tools/internal/miwifi"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS router_metrics (
  ts INTEGER NOT NULL,
  cpu_pct REAL, cpu_load REAL,
  mem_used INTEGER, mem_total INTEGER, mem_pct REAL,
  temp REAL,
  wan_up INTEGER, wan_down INTEGER,
  dev_count INTEGER, uptime INTEGER
);
CREATE INDEX IF NOT EXISTS idx_router_ts ON router_metrics(ts);

CREATE TABLE IF NOT EXISTS device_metrics (
  ts INTEGER NOT NULL,
  mac TEXT NOT NULL,
  up INTEGER, down INTEGER,
  up_total INTEGER, down_total INTEGER
);
CREATE INDEX IF NOT EXISTS idx_dev_mac_ts ON device_metrics(mac, ts);
CREATE INDEX IF NOT EXISTS idx_dev_ts ON device_metrics(ts);

CREATE TABLE IF NOT EXISTS devices (
  mac TEXT PRIMARY KEY,
  name TEXT, ip TEXT,
  first_seen INTEGER, last_seen INTEGER
);
`

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) InsertRouter(m miwifi.RouterMetrics) error {
	var temp interface{}
	if m.Temp != nil {
		temp = *m.Temp
	}
	_, err := s.db.Exec(
		`INSERT INTO router_metrics(ts,cpu_pct,cpu_load,mem_used,mem_total,mem_pct,temp,wan_up,wan_down,dev_count,uptime)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		m.TS, m.CPUPct, m.CPULoad, m.MemUsed, m.MemTotal, m.MemPct, temp, m.WANUp, m.WANDown, m.DevCount, m.Uptime,
	)
	return err
}

func (s *Store) InsertDevices(ms []miwifi.DeviceMetric) error {
	if len(ms) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO device_metrics(ts,mac,up,down,up_total,down_total) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, m := range ms {
		if _, err := stmt.Exec(m.TS, m.MAC, m.Up, m.Down, m.UpTotal, m.DownTotal); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpsertDevices(infos []miwifi.DeviceInfo, ts int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
		INSERT INTO devices(mac,name,ip,first_seen,last_seen) VALUES(?,?,?,?,?)
		ON CONFLICT(mac) DO UPDATE SET name=excluded.name, ip=excluded.ip, last_seen=excluded.last_seen`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, di := range infos {
		if _, err := stmt.Exec(di.MAC, di.Name, di.IP, ts, ts); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
```

(`countRows` 测试辅助已在 Step 2 的 `store_test.go` 中定义,`store.go` 本身不依赖 `testing`。)

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./internal/store/ -v`
Expected: PASS(3 个用例)。

- [ ] **Step 6: Commit**

```bash
git add go.mod go.sum internal/store/store.go internal/store/store_test.go
git commit -m "💾 实现 SQLite 存储:建表、写入与设备 upsert"
```

---

## Task 8: 存储 — 到期保留清理

**Files:**
- Modify: `internal/store/store.go`
- Modify: `internal/store/store_test.go`

**Interfaces:**
- Produces: `func (s *Store) Prune(before int64) (deleted int64, err error)` — 删除 `ts < before` 的 router_metrics 与 device_metrics 行,返回删除总数。

- [ ] **Step 1: 写失败测试(追加到 `store_test.go`)**

```go
func TestPrune(t *testing.T) {
	s := temp(t)
	s.InsertRouter(miwifi.RouterMetrics{TS: 100})
	s.InsertRouter(miwifi.RouterMetrics{TS: 5000})
	s.InsertDevices([]miwifi.DeviceMetric{{TS: 100, MAC: "A"}, {TS: 5000, MAC: "A"}})

	deleted, err := s.Prune(1000) // 删除 ts<1000 的
	if err != nil {
		t.Fatalf("Prune 失败: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("删除数 = %d, want 2", deleted)
	}
	if n := s.countRows(t, "router_metrics"); n != 1 {
		t.Fatalf("router_metrics 剩 %d, want 1", n)
	}
	if n := s.countRows(t, "device_metrics"); n != 1 {
		t.Fatalf("device_metrics 剩 %d, want 1", n)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/store/ -run Prune -v`
Expected: `undefined: ... Prune`。

- [ ] **Step 3: 实现 `Prune`(追加到 `store.go`)**

```go
// Prune 删除 ts < before 的所有时序行,返回删除总行数。devices 表不清理(保留名称映射)。
func (s *Store) Prune(before int64) (int64, error) {
	var total int64
	for _, tbl := range []string{"router_metrics", "device_metrics"} {
		res, err := s.db.Exec("DELETE FROM "+tbl+" WHERE ts < ?", before)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/store/ -v`
Expected: 全部 PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/store/store.go internal/store/store_test.go
git commit -m "🧹 实现存储到期保留清理 Prune"
```

---

## Task 9: 存储 — 历史查询 + 设备列表读取

**Files:**
- Create: `internal/store/query.go`
- Create: `internal/store/query_test.go`

**Interfaces:**
- Produces:
  - `type Point struct { TS int64; V float64 }`
  - `func (s *Store) QueryRouter(metric string, from, to int64) ([]Point, error)` — metric ∈ {cpu_pct,mem_pct,temp,wan_up,wan_down}。
  - `func (s *Store) QueryDevice(mac, field string, from, to int64) ([]Point, error)` — field ∈ {up,down}。
  - `func (s *Store) ListDevices() ([]miwifi.DeviceInfo, error)`。

- [ ] **Step 1: 写失败测试 `internal/store/query_test.go`**

```go
package store

import (
	"testing"

	"miwifi-tools/internal/miwifi"
)

func TestQueryRouter(t *testing.T) {
	s := temp(t)
	s.InsertRouter(miwifi.RouterMetrics{TS: 100, CPUPct: 10})
	s.InsertRouter(miwifi.RouterMetrics{TS: 200, CPUPct: 20})
	s.InsertRouter(miwifi.RouterMetrics{TS: 300, CPUPct: 30})

	pts, err := s.QueryRouter("cpu_pct", 150, 250)
	if err != nil {
		t.Fatalf("QueryRouter 失败: %v", err)
	}
	if len(pts) != 1 || pts[0].TS != 200 || pts[0].V != 20 {
		t.Fatalf("结果 = %+v, want 单点 ts=200 v=20", pts)
	}
}

func TestQueryRouterRejectsUnknownMetric(t *testing.T) {
	s := temp(t)
	if _, err := s.QueryRouter("DROP TABLE", 0, 1); err == nil {
		t.Fatal("非法 metric 应报错(防 SQL 注入)")
	}
}

func TestQueryDevice(t *testing.T) {
	s := temp(t)
	s.InsertDevices([]miwifi.DeviceMetric{
		{TS: 100, MAC: "A", Up: 5, Down: 50},
		{TS: 200, MAC: "A", Up: 6, Down: 60},
		{TS: 200, MAC: "B", Up: 9, Down: 90},
	})
	pts, err := s.QueryDevice("A", "down", 0, 1000)
	if err != nil {
		t.Fatalf("QueryDevice 失败: %v", err)
	}
	if len(pts) != 2 || pts[0].V != 50 || pts[1].V != 60 {
		t.Fatalf("结果 = %+v, 不符预期", pts)
	}
}

func TestListDevices(t *testing.T) {
	s := temp(t)
	s.UpsertDevices([]miwifi.DeviceInfo{{MAC: "A", Name: "手机", IP: "192.168.31.20"}}, 1000)
	got, err := s.ListDevices()
	if err != nil {
		t.Fatalf("ListDevices 失败: %v", err)
	}
	if len(got) != 1 || got[0].Name != "手机" {
		t.Fatalf("结果 = %+v, 不符预期", got)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/store/ -run 'Query|ListDevices' -v`
Expected: `undefined: ... QueryRouter`。

- [ ] **Step 3: 实现 `internal/store/query.go`**

```go
package store

import (
	"database/sql"
	"fmt"

	"miwifi-tools/internal/miwifi"
)

type Point struct {
	TS int64   `json:"ts"`
	V  float64 `json:"v"`
}

// 白名单防 SQL 注入:列名不能参数化,只能枚举允许值。
var routerMetrics = map[string]bool{
	"cpu_pct": true, "mem_pct": true, "temp": true, "wan_up": true, "wan_down": true,
}
var deviceFields = map[string]bool{"up": true, "down": true}

func (s *Store) QueryRouter(metric string, from, to int64) ([]Point, error) {
	if !routerMetrics[metric] {
		return nil, fmt.Errorf("非法 metric: %q", metric)
	}
	rows, err := s.db.Query(
		fmt.Sprintf("SELECT ts, %s FROM router_metrics WHERE ts>=? AND ts<=? AND %s IS NOT NULL ORDER BY ts", metric, metric),
		from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPoints(rows)
}

func (s *Store) QueryDevice(mac, field string, from, to int64) ([]Point, error) {
	if !deviceFields[field] {
		return nil, fmt.Errorf("非法 field: %q", field)
	}
	rows, err := s.db.Query(
		fmt.Sprintf("SELECT ts, %s FROM device_metrics WHERE mac=? AND ts>=? AND ts<=? ORDER BY ts", field),
		mac, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPoints(rows)
}

func (s *Store) ListDevices() ([]miwifi.DeviceInfo, error) {
	rows, err := s.db.Query("SELECT mac, name, ip FROM devices ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []miwifi.DeviceInfo
	for rows.Next() {
		var di miwifi.DeviceInfo
		if err := rows.Scan(&di.MAC, &di.Name, &di.IP); err != nil {
			return nil, err
		}
		res = append(res, di)
	}
	return res, rows.Err()
}

func scanPoints(rows *sql.Rows) ([]Point, error) {
	var pts []Point
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.TS, &p.V); err != nil {
			return nil, err
		}
		pts = append(pts, p)
	}
	return pts, rows.Err()
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/store/ -v`
Expected: 全部 PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/store/query.go internal/store/query_test.go
git commit -m "🔍 实现历史查询(白名单防注入)与设备列表读取"
```

---

## Task 10: 采集器(后台轮询循环)

后台循环:确保已登录 → 轮询状态/设备 → 盖时间戳写库 → 更新内存最新快照;出错指数退避并记录状态。用假 client/store 单测,不碰网络。

**Files:**
- Create: `internal/collector/collector.go`
- Test: `internal/collector/collector_test.go`

**Interfaces:**
- Consumes: `miwifi.Snapshot`、`miwifi.DeviceInfo`、`miwifi.RouterMetrics`。
- Produces:
  - 接口 `Source`(被 `*miwifi.Client` 满足):`Status() (*miwifi.Snapshot, error)`、`DeviceList() ([]miwifi.DeviceInfo, error)`。
  - 接口 `Sink`(被 `*store.Store` 满足):`InsertRouter(miwifi.RouterMetrics) error`、`InsertDevices([]miwifi.DeviceMetric) error`、`UpsertDevices([]miwifi.DeviceInfo, int64) error`。
  - `type Collector struct{...}`
  - `func New(src Source, sink Sink, cfg Config) *Collector`
  - `type Config struct { Interval, DevicePersist time.Duration }`
  - `func (c *Collector) PollOnce(now int64) error` — 单次采集(可测试)。
  - `func (c *Collector) Latest() *miwifi.Snapshot` — 内存最新快照(线程安全)。
  - `func (c *Collector) Run(ctx context.Context, nowFn func() int64)` — 阻塞循环,直至 ctx 取消。

- [ ] **Step 1: 写失败测试 `internal/collector/collector_test.go`**

```go
package collector

import (
	"errors"
	"testing"
	"time"

	"miwifi-tools/internal/miwifi"
)

type fakeSrc struct {
	snap *miwifi.Snapshot
	devs []miwifi.DeviceInfo
	err  error
}

func (f *fakeSrc) Status() (*miwifi.Snapshot, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.snap, nil
}
func (f *fakeSrc) DeviceList() ([]miwifi.DeviceInfo, error) { return f.devs, nil }

type fakeSink struct {
	routers []miwifi.RouterMetrics
	devs    []miwifi.DeviceMetric
	infos   []miwifi.DeviceInfo
}

func (f *fakeSink) InsertRouter(m miwifi.RouterMetrics) error { f.routers = append(f.routers, m); return nil }
func (f *fakeSink) InsertDevices(ms []miwifi.DeviceMetric) error {
	f.devs = append(f.devs, ms...)
	return nil
}
func (f *fakeSink) UpsertDevices(is []miwifi.DeviceInfo, ts int64) error {
	f.infos = append(f.infos, is...)
	return nil
}

func sampleSnap() *miwifi.Snapshot {
	return &miwifi.Snapshot{
		Router:  miwifi.RouterMetrics{CPUPct: 18},
		Devices: []miwifi.DeviceMetric{{MAC: "A", Up: 1, Down: 2}},
	}
}

func TestPollOnceStampsAndStores(t *testing.T) {
	src := &fakeSrc{snap: sampleSnap(), devs: []miwifi.DeviceInfo{{MAC: "A", Name: "手机"}}}
	sink := &fakeSink{}
	c := New(src, sink, Config{Interval: time.Second, DevicePersist: 5 * time.Second})

	if err := c.PollOnce(1000); err != nil {
		t.Fatalf("PollOnce 失败: %v", err)
	}
	if len(sink.routers) != 1 || sink.routers[0].TS != 1000 {
		t.Fatalf("router 未盖戳入库: %+v", sink.routers)
	}
	// 首次轮询应持久化设备(距上次 >=DevicePersist)
	if len(sink.devs) != 1 || sink.devs[0].TS != 1000 {
		t.Fatalf("device 未入库: %+v", sink.devs)
	}
	if c.Latest() == nil || c.Latest().Router.CPUPct != 18 {
		t.Fatalf("Latest 快照不对: %+v", c.Latest())
	}
}

// 设备持久化按 DevicePersist 降频:间隔不足时不写设备,但路由器每次都写。
func TestDevicePersistThrottle(t *testing.T) {
	src := &fakeSrc{snap: sampleSnap()}
	sink := &fakeSink{}
	c := New(src, sink, Config{Interval: time.Second, DevicePersist: 5 * time.Second})

	c.PollOnce(1000) // t=1000 写设备
	c.PollOnce(1002) // +2s 不写设备
	c.PollOnce(1006) // +6s 距上次写(1000)≥5s,写设备

	if len(sink.routers) != 3 {
		t.Fatalf("router 应写 3 次, 实际 %d", len(sink.routers))
	}
	if len(sink.devs) != 2 {
		t.Fatalf("device 应写 2 次(1000,1006), 实际 %d", len(sink.devs))
	}
}

func TestPollOnceErrorPropagates(t *testing.T) {
	src := &fakeSrc{err: errors.New("boom")}
	c := New(src, &fakeSink{}, Config{Interval: time.Second, DevicePersist: time.Second})
	if err := c.PollOnce(1000); err == nil {
		t.Fatal("Status 出错时 PollOnce 应返回错误")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/collector/ -v`
Expected: `undefined: New`。

- [ ] **Step 3: 实现 `internal/collector/collector.go`**

```go
package collector

import (
	"context"
	"sync"
	"time"

	"miwifi-tools/internal/miwifi"
)

type Source interface {
	Status() (*miwifi.Snapshot, error)
	DeviceList() ([]miwifi.DeviceInfo, error)
}

type Sink interface {
	InsertRouter(miwifi.RouterMetrics) error
	InsertDevices([]miwifi.DeviceMetric) error
	UpsertDevices([]miwifi.DeviceInfo, int64) error
}

type Config struct {
	Interval      time.Duration // 轮询间隔(路由器级写入节奏)
	DevicePersist time.Duration // 设备级持久化最小间隔
}

type Status struct {
	Connected bool
	LastPoll  int64
	LastError string
}

type Collector struct {
	src Source
	sink Sink
	cfg Config

	mu             sync.RWMutex
	last           *miwifi.Snapshot
	status         Status
	lastDeviceSave int64
}

func New(src Source, sink Sink, cfg Config) *Collector {
	return &Collector{src: src, sink: sink, cfg: cfg}
}

func (c *Collector) Latest() *miwifi.Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.last
}

func (c *Collector) GetStatus() Status {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.status
}

// PollOnce 采一次:取状态、盖时间戳、写库、更新内存快照。now 为 unix 秒。
func (c *Collector) PollOnce(now int64) error {
	snap, err := c.src.Status()
	if err != nil {
		c.setError(err)
		return err
	}
	snap.Router.TS = now
	for i := range snap.Devices {
		snap.Devices[i].TS = now
	}

	if err := c.sink.InsertRouter(snap.Router); err != nil {
		c.setError(err)
		return err
	}

	c.mu.Lock()
	saveDevices := c.lastDeviceSave == 0 || now-c.lastDeviceSave >= int64(c.cfg.DevicePersist/time.Second)
	c.mu.Unlock()

	if saveDevices {
		if err := c.sink.InsertDevices(snap.Devices); err != nil {
			c.setError(err)
			return err
		}
		if infos, derr := c.src.DeviceList(); derr == nil {
			c.sink.UpsertDevices(infos, now)
		}
		c.mu.Lock()
		c.lastDeviceSave = now
		c.mu.Unlock()
	}

	c.mu.Lock()
	c.last = snap
	c.status = Status{Connected: true, LastPoll: now, LastError: ""}
	c.mu.Unlock()
	return nil
}

func (c *Collector) setError(err error) {
	c.mu.Lock()
	c.status.Connected = false
	c.status.LastError = err.Error()
	c.mu.Unlock()
}

// Run 阻塞轮询直至 ctx 取消;出错时指数退避(上限 30s)。
func (c *Collector) Run(ctx context.Context, nowFn func() int64) {
	backoff := c.cfg.Interval
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		err := c.PollOnce(nowFn())
		wait := c.cfg.Interval
		if err != nil {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			wait = backoff
		} else {
			backoff = c.cfg.Interval
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/collector/ -v`
Expected: 全部 PASS(3 个用例)。

- [ ] **Step 5: Commit**

```bash
git add internal/collector/collector.go internal/collector/collector_test.go
git commit -m "⏱️ 实现后台采集器:轮询、降频持久化、退避重连"
```

---

## Task 11: `--record` CLI + 保留循环 + 真机记录验证

把客户端、采集器、存储装到一起:登录后持续采集入库,周期清理 7 天前数据。这是第二个真机验证点。

**Files:**
- Modify: `cmd/miwifi-dashboard/main.go`

**Interfaces:**
- Consumes: `miwifi.NewClient`、`store.Open`、`store.Prune`、`collector.New`、`collector.Run`。

- [ ] **Step 1: 给 main 增加 `--record` 与相关标志**

在 Task 6 的 `var ( ... )` flag 块**之后**、`flag.Parse()` **之前**,插入以下语句(用 `:=` 声明,故不能放进 `var` 块内):

```go
	record := flag.Bool("record", false, "持续采集并记录到本地数据库")
	dbPath := flag.String("db", "miwifi.db", "SQLite 数据库路径")
	interval := flag.Duration("interval", 2*time.Second, "轮询间隔")
	devInterval := flag.Duration("device-interval", 5*time.Second, "每设备持久化最小间隔")
	retentionDays := flag.Int("retention-days", 7, "历史保留天数")
```

在 `*dump || *rawPath != ""` 分支之后、最后的提示之前加入:

```go
	if *record {
		runRecord(*ip, resolvePassword(*password), *dbPath, *interval, *devInterval, *retentionDays)
		return
	}
```

并在 import 补 `context`、`time`、`os/signal`、`syscall`、`miwifi-tools/internal/store`、`miwifi-tools/internal/collector`。

- [ ] **Step 2: 实现 `runRecord`**

```go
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
```

- [ ] **Step 3: 编译确认无误**

Run: `go build ./...`
Expected: 无错误。

- [ ] **Step 4: 单测全绿**

Run: `go test ./...`
Expected: 所有包 PASS。

- [ ] **Step 5: 【真机】验证 `--record`**

> 在能连 `192.168.31.1` 的机器上(Windows 跑 exe,或可联通的机器 `go run`)。

```bash
# 跑 ~30 秒后 Ctrl+C
miwifi-dashboard.exe --record --db miwifi.db
```
观察终端进度行 CPU/内存/WAN/设备数在变化。停止后核对数据库:

```bash
# 任意带 sqlite3 的机器,或用 --dump 旁证;此处用 sqlite3 检查
sqlite3 miwifi.db "SELECT COUNT(*) FROM router_metrics; SELECT COUNT(*) FROM device_metrics; SELECT COUNT(*) FROM devices;"
```
Expected:router_metrics 行数 ≈ 运行秒数/2;device_metrics 行数 ≈ 运行秒数/5 × 设备数;devices 有命名记录。

**核对清单:**
- [ ] 进度行数值随真实流量变化?
- [ ] 三张表都有数据且数量级合理?
- [ ] 停止后 DB 文件保留、可再次 `--record` 续写?

- [ ] **Step 6: Commit**

```bash
git add cmd/miwifi-dashboard/main.go
git commit -m "📼 加入 --record:持续采集入库 + 保留清理,真机验证通过"
```

---

## 计划一完成标准(Definition of Done)

- [ ] `go test ./...` 全绿。
- [ ] 在真机网络里 `--dump` 能打印对得上的 CPU/内存/温度(或确认无温度)/WAN/每设备速度。
- [ ] `--record` 能持续入库,三张表数据合理,保留清理生效。
- [ ] 解析器 fixture 已用真机原始返回校正(若与样例不同)。
- [ ] 唯一第三方依赖是 `modernc.org/sqlite`,`go build` 无 cgo。

完成后再开**计划二**(Web 服务 + SSE + 暗色仪表盘前端 + 自动开浏览器 + 交叉编译发布),在此后端之上构建。

---

## 自检(对照 spec)

- **数据通路/登录**:Task 2(算法)+ Task 5(HTTP)+ Task 6(真机校正)覆盖 spec §5。
- **CPU/内存/温度/WAN/每设备**:Task 3 解析覆盖 spec §1、§5.2;温度缺失置 nil 覆盖"不伪造"。
- **设备名映射**:Task 4 + Task 7 UpsertDevices 覆盖 spec §5.2。
- **存储/表结构/保留**:Task 7/8/9 覆盖 spec §7(7 天保留、每设备 5s 降频在 Task 10 throttle 实现)。
- **后台持续采集**:Task 10/11 覆盖 spec §3 Collector「浏览器无关、持续记历史」。
- **凭证仅内存**:Task 6/11 的 `resolvePassword` 不写盘,覆盖 spec §6。
- **韧性/退避/错误可见**:Task 10 Run 退避 + Status 覆盖 spec §10。
- **调试原始返回**:Task 6 `--raw` 覆盖 spec §5.3(前端面板在计划二)。
- **SSE/Web/前端/自动开浏览器/交叉编译发布**:不在本计划——属计划二(已在 DoD 后注明)。
- **测试策略 TDD**:每个解析/存储/采集任务先写测试,覆盖 spec §11。
