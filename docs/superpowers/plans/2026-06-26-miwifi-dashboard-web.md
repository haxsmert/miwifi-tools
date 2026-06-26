# 小米万兆路由器监控 — 计划二:Web 仪表盘 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在计划一的后端之上,加一个本地 Web 仪表盘:浏览器登录路由器后,单页实时看 CPU/内存/WAN/每设备网速 + 历史趋势,无参数双击 exe 即启动并自动开浏览器。

**Architecture:** 扩展同一个 Go 二进制,新增 `internal/server`(HTTP 路由 + 会话 + SSE + 静态资源),复用计划一的 `miwifi.Client`/`collector`/`store`。前端为 `go:embed` 内嵌的 vanilla HTML/CSS/JS + 本地 vendored uPlot,无构建步骤。

**Tech Stack:** Go 1.22+,标准库 `net/http`/`embed`,SSE(text/event-stream),uPlot(前端图表),复用 modernc.org/sqlite。

## Global Constraints

- Go,**CGO_ENABLED=0**(交叉编译到 Windows;在 Windows 开发可直接 `go build`)。
- 唯一新增前端依赖:uPlot(本地 vendored 到 `web/vendor/`,无运行时 CDN)。后端不引入新第三方包。
- 密码只在内存,绝不写盘。
- HTTP 默认仅绑 `127.0.0.1:8080`(可配),不暴露局域网。
- 前端 vanilla、无构建步骤;暗色、信息密、有序、响应式(桌面优先)。
- 温度显示 **N/A**(此型号 Web API 不提供),不伪造。
- 模块路径 `miwifi-tools`。

---

## 开发环境(Windows)

```powershell
# 确认 Go(1.22+)
go version
# 跑测试
go test ./...
# 本地起仪表盘(开发时)
go run ./cmd/miwifi-dashboard --serve
```

---

## 文件结构(新增/修改)

```
cmd/miwifi-dashboard/main.go            修改:新增 --serve / 无参数默认 = 启动仪表盘
internal/server/server.go               Server 结构、Config、会话生命周期、Handler() 路由
internal/server/server_test.go
internal/server/handlers.go             API 处理器:login/logout/status/history/devices/raw
internal/server/handlers_test.go
internal/server/sse.go                  /api/live SSE 推送
internal/server/sse_test.go
internal/server/browser.go              跨平台打开默认浏览器
internal/server/web.go                  go:embed web/ + 静态资源 http.Handler
internal/server/web/index.html          单页:登录 + 仪表盘骨架
internal/server/web/style.css           暗色、信息密、响应式样式
internal/server/web/app.js              前端逻辑:登录/SSE/卡片/uPlot/设备表/历史/调试
internal/server/web/vendor/uPlot.iife.min.js   vendored(任务里下载)
internal/server/web/vendor/uPlot.min.css       vendored

> embed 注意:`go:embed` 路径不允许 `..`,所以前端资源放在 `internal/server/web/`
> (与 web.go 同目录),用 `//go:embed all:web` 内嵌。
```

---

## Task 1: Web 服务脚手架 + 内嵌静态资源 + 启动模式

**Files:**
- Create: `internal/server/server.go`, `internal/server/web.go`, `internal/server/browser.go`
- Create: `internal/server/web/index.html`(占位,任务 6 充实)
- Modify: `cmd/miwifi-dashboard/main.go`
- Test: `internal/server/server_test.go`

**Interfaces:**
- Produces:
  - `type Config struct { Addr, DBPath string; Interval, DevicePersist time.Duration; RetentionDays int }`
  - `func New(cfg Config, st *store.Store) *Server`
  - `func (s *Server) Handler() http.Handler` — 完整路由(本任务先挂 `/` 静态 + 占位 API)
  - `func OpenBrowser(url string) error`

- [ ] **Step 1: 写失败测试 `internal/server/server_test.go`**

```go
package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"miwifi-tools/internal/store"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return New(Config{Addr: "127.0.0.1:0"}, st)
}

func TestServesIndex(t *testing.T) {
	srv := httptest.NewServer(newTestServer(t).Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("状态码 = %d, want 200", resp.StatusCode)
	}
	buf := make([]byte, 256)
	n, _ := resp.Body.Read(buf)
	if !strings.Contains(string(buf[:n]), "<!DOCTYPE html>") {
		t.Errorf("/ 未返回 HTML 页面")
	}
}

// 未登录时 /api/status 应返回未连接,而非 panic。
func TestStatusWhenNotLoggedIn(t *testing.T) {
	srv := httptest.NewServer(newTestServer(t).Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/status")
	if err != nil {
		t.Fatalf("GET /api/status: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("状态码 = %d, want 200", resp.StatusCode)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/server/ -v`
Expected: 编译失败 / `undefined: New`。

- [ ] **Step 3: 写占位首页 `internal/server/web/index.html`**

```html
<!DOCTYPE html>
<html lang="zh">
<head><meta charset="utf-8"><title>MiWiFi 监控</title></head>
<body><div id="app">加载中…</div></body>
</html>
```

- [ ] **Step 4: 写 `internal/server/web.go`(内嵌静态资源)**

```go
package server

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed all:web
var webFS embed.FS

// staticHandler 返回内嵌 web/ 目录的静态文件处理器(根为 internal/server/web/)。
func staticHandler() http.Handler {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err) // embed 路径固定,出错即编译期布局问题
	}
	return http.FileServer(http.FS(sub))
}
```

> `//go:embed all:web` 内嵌的是 `internal/server/web/`(与本文件同目录的子目录)。
> `all:` 前缀确保以 `_`/`.` 开头的文件也被包含。前端资源必须放在此目录下。

- [ ] **Step 5: 写 `internal/server/browser.go`**

```go
package server

import (
	"os/exec"
	"runtime"
)

// OpenBrowser 用系统默认浏览器打开 url;失败返回错误(调用方可忽略)。
func OpenBrowser(url string) error {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "windows":
		cmd, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		cmd, args = "open", []string{url}
	default:
		cmd, args = "xdg-open", []string{url}
	}
	return exec.Command(cmd, args...).Start()
}
```

- [ ] **Step 6: 写 `internal/server/server.go`**

```go
package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"miwifi-tools/internal/collector"
	"miwifi-tools/internal/miwifi"
	"miwifi-tools/internal/store"
)

type Config struct {
	Addr          string
	DBPath        string
	Interval      time.Duration
	DevicePersist time.Duration
	RetentionDays int
}

// session 是一次登录后的活动会话:客户端 + 采集器 + 取消函数。
type session struct {
	client *miwifi.Client
	col    *collector.Collector
	cancel context.CancelFunc
}

type Server struct {
	cfg   Config
	store *store.Store
	nowFn func() int64

	mu   sync.Mutex
	sess *session
}

func New(cfg Config, st *store.Store) *Server {
	return &Server{cfg: cfg, store: st, nowFn: func() int64 { return time.Now().Unix() }}
}

// liveSource 是 SSE/status 需要的最小接口(由 *collector.Collector 满足)。
type liveSource interface {
	Latest() *miwifi.Snapshot
	GetStatus() collector.Status
}

// source 返回当前会话的实时数据源,未登录返回 nil。
func (s *Server) source() liveSource {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		return nil
	}
	return s.sess.col
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/login", s.handleLogin)
	mux.HandleFunc("/api/logout", s.handleLogout)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/live", s.handleLive)
	mux.HandleFunc("/api/history", s.handleHistory)
	mux.HandleFunc("/api/devices", s.handleDevices)
	mux.HandleFunc("/api/raw", s.handleRaw)
	mux.Handle("/", staticHandler())
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// 占位处理器(后续任务实现);先让本任务路由可编译可测。
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request)  { writeJSON(w, 501, map[string]string{"error": "未实现"}) }
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]bool{"ok": true}) }
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	src := s.source()
	if src == nil {
		writeJSON(w, 200, map[string]any{"connected": false})
		return
	}
	st := src.GetStatus()
	writeJSON(w, 200, map[string]any{"connected": st.Connected, "lastPoll": st.LastPoll, "lastError": st.LastError})
}
func (s *Server) handleLive(w http.ResponseWriter, r *http.Request)    { writeJSON(w, 501, map[string]string{"error": "未实现"}) }
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) { writeJSON(w, 501, map[string]string{"error": "未实现"}) }
func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) { writeJSON(w, 501, map[string]string{"error": "未实现"}) }
func (s *Server) handleRaw(w http.ResponseWriter, r *http.Request)     { writeJSON(w, 501, map[string]string{"error": "未实现"}) }
```

- [ ] **Step 7: 运行测试确认通过**

Run: `go test ./internal/server/ -v`
Expected: PASS(TestServesIndex、TestStatusWhenNotLoggedIn)。

- [ ] **Step 8: 修改 `cmd/miwifi-dashboard/main.go` 加入 `--serve` / 无参默认**

在 flag 区(`flag.Parse()` 之前)追加:
```go
	serve := flag.Bool("serve", false, "启动 Web 仪表盘(无参数双击也走此模式)")
	addr := flag.String("addr", "127.0.0.1:8080", "Web 服务监听地址")
	noOpen := flag.Bool("no-open", false, "不自动打开浏览器")
```
在 `*record` 分支之后、最后的提示之前加入:
```go
	// 无任何动作参数(双击场景)默认启动仪表盘
	if *serve || (!*dump && *rawPath == "" && !*record) {
		runServe(*addr, *dbPath, *interval, *devInterval, *retentionDays, *noOpen)
		return
	}
```
补 import:`miwifi-tools/internal/server`。

- [ ] **Step 9: 实现 `runServe`(追加到 main.go)**

```go
func runServe(addr, dbPath string, interval, devInterval time.Duration, retentionDays int, noOpen bool) {
	db, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打开数据库失败:", err)
		os.Exit(1)
	}
	defer db.Close()

	srv := server.New(server.Config{
		Addr: addr, DBPath: dbPath, Interval: interval,
		DevicePersist: devInterval, RetentionDays: retentionDays,
	}, db)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	url := "http://" + addr + "/"
	fmt.Fprintln(os.Stderr, "仪表盘已启动:", url, "(Ctrl+C 停止)")
	if !noOpen {
		go func() { time.Sleep(500 * time.Millisecond); server.OpenBrowser(url) }()
	}

	if err := srv.Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "服务退出:", err)
	}
}
```

- [ ] **Step 10: 实现 `Server.Run`(追加到 server.go)**

```go
// Run 启动 HTTP 服务并阻塞,直至 ctx 取消;期间每小时清理过期历史。
func (s *Server) Run(ctx context.Context) error {
	srv := &http.Server{Addr: s.cfg.Addr, Handler: s.Handler()}

	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if s.cfg.RetentionDays > 0 {
					cutoff := s.nowFn() - int64(s.cfg.RetentionDays)*86400
					s.store.Prune(cutoff)
				}
			}
		}
	}()

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(shutCtx)
		s.stopSession()
	}()

	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}

// stopSession 停止当前会话的采集器(若有)。
func (s *Server) stopSession() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess != nil {
		s.sess.cancel()
		s.sess = nil
	}
}
```

- [ ] **Step 11: 编译 + 全测试**

Run: `go build ./... && go test ./...`
Expected: 编译无误,所有包测试通过。

- [ ] **Step 12: Commit**

```bash
git add internal/server cmd/miwifi-dashboard/main.go
git commit -m "🌐 计划二: Web 服务脚手架 + 内嵌静态资源 + --serve/双击启动"
```

---

## Task 2: 登录 / 登出 / 状态 处理器(启动采集器)

**Files:**
- Modify: `internal/server/handlers.go`(新建,移入并实现 login/logout/status)
- Modify: `internal/server/server.go`(从占位移除 login/logout)
- Test: `internal/server/handlers_test.go`

**Interfaces:**
- Consumes: `miwifi.NewClient`/`Login`、`collector.New`/`Run`/`Config`、`store.Store`。
- Produces:
  - `POST /api/login {ip,password}` → 登录 + 启动采集器;成功 `{ok:true}`,失败 4xx `{error}`。
  - `POST /api/logout` → 停止会话。
  - `GET /api/status` → `{connected,lastPoll,lastError}`。

- [ ] **Step 1: 写失败测试 `internal/server/handlers_test.go`**

```go
package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeRouter 起一个宽松的假 MiWiFi 路由器:接受任意合法登录返回 stok。
// (登录哈希算法已在 miwifi 包单测,这里只验服务端装配。)
func fakeRouter(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/luci/api/xqsystem/init_info", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"newEncryptMode":1}`)
	})
	mux.HandleFunc("/cgi-bin/luci/web", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<script>var deviceId='AA:BB:CC:DD:EE:FF';</script>`)
	})
	mux.HandleFunc("/cgi-bin/luci/api/xqsystem/login", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.FormValue("nonce") == "" || r.FormValue("password") == "" {
			fmt.Fprint(w, `{"code":401,"msg":"not auth"}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"token":"STOK1","url":"/cgi-bin/luci/;stok=STOK1/web/home"}`)
	})
	mux.HandleFunc("/cgi-bin/luci/;stok=STOK1/api/misystem/status", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"cpu":{"load":0.2},"mem":{"usage":0.25,"total":"2GB"},"wan":{"upspeed":"100","downspeed":"200"},"count":{"online":3},"upTime":"123","dev":[{"mac":"M1","devname":"d1","upspeed":"1","downspeed":"2","upload":"3","download":"4"}]}`)
	})
	mux.HandleFunc("/cgi-bin/luci/;stok=STOK1/api/misystem/devicelist", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"list":[{"mac":"M1","name":"d1","ip":[{"ip":"192.168.31.5"}]}]}`)
	})
	return httptest.NewServer(mux)
}

// loginVia 用给定 ip 调 /api/login,返回 HTTP 状态码。
func loginVia(t *testing.T, base, ip string) int {
	t.Helper()
	body := strings.NewReader(fmt.Sprintf(`{"ip":%q,"password":"x"}`, ip))
	resp, err := http.Post(base+"/api/login", "application/json", body)
	if err != nil {
		t.Fatalf("POST /api/login: %v", err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestLoginStartsSessionThenStatusConnected(t *testing.T) {
	router := fakeRouter(t)
	defer router.Close()
	s := newTestServer(t)
	s.cfg.Interval, s.cfg.DevicePersist = 20*time.Millisecond, 20*time.Millisecond
	api := httptest.NewServer(s.Handler())
	defer api.Close()

	ip := strings.TrimPrefix(router.URL, "http://")
	if code := loginVia(t, api.URL, ip); code != 200 {
		t.Fatalf("login 状态码 = %d, want 200", code)
	}

	// 采集器跑几轮后,status 应 connected
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, _ := http.Get(api.URL + "/api/status")
		var st struct {
			Connected bool `json:"connected"`
		}
		json.NewDecoder(resp.Body).Decode(&st)
		resp.Body.Close()
		if st.Connected {
			return // 成功
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("登录后采集器未在超时内进入 connected")
}

func TestLoginBadRouterFails(t *testing.T) {
	s := newTestServer(t)
	api := httptest.NewServer(s.Handler())
	defer api.Close()
	// 指向一个不存在的地址 → 登录失败
	if code := loginVia(t, api.URL, "127.0.0.1:1"); code == 200 {
		t.Fatal("连不上路由器时 login 不应返回 200")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/server/ -run Login -v`
Expected: FAIL(login 占位返回 501)。

- [ ] **Step 3: 写 `internal/server/handlers.go`,实现 login/logout/status**

```go
package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"miwifi-tools/internal/collector"
	"miwifi-tools/internal/miwifi"
)

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "仅支持 POST"})
		return
	}
	var req struct {
		IP       string `json:"ip"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求体非法 JSON"})
		return
	}
	if req.IP == "" {
		req.IP = "192.168.31.1"
	}
	base := req.IP
	if !strings.HasPrefix(base, "http") {
		base = "http://" + base
	}

	client := miwifi.NewClient(base)
	if err := client.Login(req.Password); err != nil {
		writeJSON(w, 401, map[string]string{"error": err.Error()})
		return
	}

	// 停掉旧会话,起新会话
	s.stopSession()
	col := collector.New(client, s.store, collector.Config{
		Interval: s.cfg.Interval, DevicePersist: s.cfg.DevicePersist,
	})
	ctx, cancel := context.WithCancel(context.Background())
	go col.Run(ctx, s.nowFn)

	s.mu.Lock()
	s.sess = &session{client: client, col: col, cancel: cancel}
	s.mu.Unlock()

	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.stopSession()
	writeJSON(w, 200, map[string]bool{"ok": true})
}
```

> 注:`server.go` 里 Task 1 的占位 `handleLogin`/`handleLogout` 要删掉(现由 handlers.go 实现);`handleStatus` 保留在 server.go(Task 1 已实现真逻辑)。确保无重复定义、`go build` 通过。

- [ ] **Step 4: 删除 server.go 中重复的占位 handleLogin/handleLogout**

从 `server.go` 删除占位的 `handleLogin` 和 `handleLogout` 两个方法(保留 handleStatus/handleLive/handleHistory/handleDevices/handleRaw)。`context` 若在 server.go 已 import 则保留。

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./internal/server/ -v`
Expected: PASS(含 TestLoginStartsSessionThenStatusConnected、TestLoginBadRouterFails)。

- [ ] **Step 6: Commit**

```bash
git add internal/server
git commit -m "🔐 计划二: 登录启动采集器 + 登出 + 状态接口"
```

---

## Task 3: SSE 实时推送 `/api/live`

**Files:**
- Create: `internal/server/sse.go`
- Modify: `internal/server/server.go`(删除占位 handleLive)
- Test: `internal/server/sse_test.go`

**Interfaces:**
- Produces: `GET /api/live` — `text/event-stream`,每 `Interval` 推一条 `data: <json>\n\n`,json 为 `{router:{...}, devices:[{mac,name,ip,up,down}]}`。未登录返回 409。

- [ ] **Step 1: 写失败测试 `internal/server/sse_test.go`**

```go
package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLiveStreamsSnapshot(t *testing.T) {
	router := fakeRouter(t)
	defer router.Close()
	s := newTestServer(t)
	s.cfg.Interval, s.cfg.DevicePersist = 20*time.Millisecond, 20*time.Millisecond
	api := httptest.NewServer(s.Handler())
	defer api.Close()

	ip := strings.TrimPrefix(router.URL, "http://")
	if code := loginVia(t, api.URL, ip); code != 200 {
		t.Fatalf("login = %d", code)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", api.URL+"/api/live", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/live: %v", err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "data:") {
			if !strings.Contains(line, "\"router\"") || !strings.Contains(line, "\"devices\"") {
				t.Fatalf("SSE data 不含 router/devices: %s", line)
			}
			return // 收到一条合法事件即通过
		}
	}
	t.Fatal("未收到任何 SSE data 事件")
}

func TestLiveWhenNotLoggedIn(t *testing.T) {
	s := newTestServer(t)
	api := httptest.NewServer(s.Handler())
	defer api.Close()
	resp, err := http.Get(api.URL + "/api/live")
	if err != nil {
		t.Fatalf("GET /api/live: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 409 {
		t.Fatalf("未登录 /api/live 状态码 = %d, want 409", resp.StatusCode)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/server/ -run Live -v`
Expected: FAIL(占位 501)。

- [ ] **Step 3: 实现 `internal/server/sse.go`**

```go
package server

import (
	"encoding/json"
	"fmt"
	"net/http"

	"miwifi-tools/internal/miwifi"
)

type liveDevice struct {
	MAC  string `json:"mac"`
	Name string `json:"name"`
	IP   string `json:"ip"`
	Up   int64  `json:"up"`
	Down int64  `json:"down"`
}

type livePayload struct {
	Router  miwifi.RouterMetrics `json:"router"`
	Devices []liveDevice         `json:"devices"`
}

// enrich 把采集器快照 + 设备名映射拼成前端要的 payload。
func (s *Server) enrich(snap *miwifi.Snapshot) livePayload {
	names := map[string]miwifi.DeviceInfo{}
	if infos, err := s.store.ListDevices(); err == nil {
		for _, di := range infos {
			names[di.MAC] = di
		}
	}
	devs := make([]liveDevice, 0, len(snap.Devices))
	for _, d := range snap.Devices {
		info := names[d.MAC]
		devs = append(devs, liveDevice{MAC: d.MAC, Name: info.Name, IP: info.IP, Up: d.Up, Down: d.Down})
	}
	return livePayload{Router: snap.Router, Devices: devs}
}

func (s *Server) handleLive(w http.ResponseWriter, r *http.Request) {
	src := s.source()
	if src == nil {
		writeJSON(w, 409, map[string]string{"error": "未登录"})
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, 500, map[string]string{"error": "不支持流式输出"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	send := func() {
		snap := src.Latest()
		if snap == nil {
			return
		}
		b, _ := json.Marshal(s.enrich(snap))
		fmt.Fprintf(w, "data: %s\n\n", b)
		fl.Flush()
	}

	send() // 立即推一帧
	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			send()
		}
	}
}
```

> 注:sse.go 需要 import `"time"`;handleLive 用了 `s.cfg.Interval`,若为 0(测试未设)会 panic,实际运行默认 2s。本任务测试已显式设 Interval。生产 runServe 传入默认值。

- [ ] **Step 4: 删除 server.go 中占位 handleLive**

从 `server.go` 删除占位 `handleLive` 方法(现由 sse.go 实现)。

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./internal/server/ -v`
Expected: PASS(含 Live 两用例)。

- [ ] **Step 6: Commit**

```bash
git add internal/server
git commit -m "📡 计划二: SSE 实时推送 /api/live(含设备名拼接)"
```

---

## Task 4: 历史 / 设备 处理器

**Files:**
- Modify: `internal/server/handlers.go`
- Modify: `internal/server/server.go`(删占位 handleHistory/handleDevices)
- Test: `internal/server/handlers_test.go`(追加)

**Interfaces:**
- Produces:
  - `GET /api/history?metric=&from=&to=` → `[{ts,v}]`(路由器级:cpu_pct/mem_pct/wan_up/wan_down)。
  - `GET /api/history?mac=&field=&from=&to=` → `[{ts,v}]`(设备级:field=up/down)。
  - `GET /api/devices` → `[{mac,name,ip}]`。

- [ ] **Step 1: 写失败测试(追加到 handlers_test.go)**

```go
func TestHistoryAndDevices(t *testing.T) {
	s := newTestServer(t)
	// 直接往 store 塞数据
	s.store.InsertRouter(miwifiRouter(100, 10))
	s.store.InsertRouter(miwifiRouter(200, 20))
	s.store.UpsertDevices([]miwifiDeviceInfo("M1", "手机", "192.168.31.5"), 100)
	api := httptest.NewServer(s.Handler())
	defer api.Close()

	// 路由器历史
	resp, _ := http.Get(api.URL + "/api/history?metric=cpu_pct&from=0&to=1000")
	var pts []struct {
		TS int64   `json:"ts"`
		V  float64 `json:"v"`
	}
	json.NewDecoder(resp.Body).Decode(&pts)
	resp.Body.Close()
	if len(pts) != 2 {
		t.Fatalf("history 点数 = %d, want 2", len(pts))
	}

	// 非法 metric 应 400
	resp2, _ := http.Get(api.URL + "/api/history?metric=DROP&from=0&to=1")
	resp2.Body.Close()
	if resp2.StatusCode != 400 {
		t.Fatalf("非法 metric 状态码 = %d, want 400", resp2.StatusCode)
	}

	// 设备列表
	resp3, _ := http.Get(api.URL + "/api/devices")
	var devs []struct {
		Name string `json:"name"`
	}
	json.NewDecoder(resp3.Body).Decode(&devs)
	resp3.Body.Close()
	if len(devs) != 1 || devs[0].Name != "手机" {
		t.Fatalf("devices = %+v, 不符预期", devs)
	}
}
```

辅助构造函数(加到 handlers_test.go,避免内联冗长):
```go
func miwifiRouter(ts int64, cpu float64) miwifi.RouterMetrics {
	return miwifi.RouterMetrics{TS: ts, CPUPct: cpu, MemPct: 25}
}
func miwifiDeviceInfo(mac, name, ip string) []miwifi.DeviceInfo {
	return []miwifi.DeviceInfo{{MAC: mac, Name: name, IP: ip}}
}
```
并在 handlers_test.go 顶部 import `"miwifi-tools/internal/miwifi"`。

> 注:`UpsertDevices` 入参是 `[]miwifi.DeviceInfo`,上面 `miwifiDeviceInfo(...)` 已返回切片,调用处写 `s.store.UpsertDevices(miwifiDeviceInfo("M1","手机","192.168.31.5"), 100)`。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/server/ -run HistoryAndDevices -v`
Expected: FAIL(占位 501)。

- [ ] **Step 3: 实现(追加到 handlers.go)**

```go
import "strconv"  // 加到 handlers.go 的 import 块

func parseRange(r *http.Request) (from, to int64) {
	from, _ = strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
	to, _ = strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
	if to == 0 {
		to = 1<<62 - 1
	}
	return
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := parseRange(r)
	if mac := q.Get("mac"); mac != "" {
		pts, err := s.store.QueryDevice(mac, q.Get("field"), from, to)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, pts)
		return
	}
	pts, err := s.store.QueryRouter(q.Get("metric"), from, to)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, pts)
}

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	devs, err := s.store.ListDevices()
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, devs)
}
```

- [ ] **Step 4: 删除 server.go 中占位 handleHistory/handleDevices**

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./internal/server/ -v`
Expected: 全 PASS。

- [ ] **Step 6: Commit**

```bash
git add internal/server
git commit -m "🔍 计划二: 历史查询 + 设备列表接口"
```

---

## Task 5: 原始调试接口 `/api/raw`

**Files:**
- Modify: `internal/server/handlers.go`
- Modify: `internal/server/server.go`(删占位 handleRaw)
- Test: `internal/server/handlers_test.go`(追加)

**Interfaces:**
- Produces: `GET /api/raw?endpoint=misystem/status` → 透传当前会话 client 的原始字节(`Content-Type: application/json`)。未登录 409。

- [ ] **Step 1: 写失败测试(追加)**

```go
func TestRawPassthrough(t *testing.T) {
	router := fakeRouter(t)
	defer router.Close()
	s := newTestServer(t)
	s.cfg.Interval, s.cfg.DevicePersist = 50*time.Millisecond, 50*time.Millisecond
	api := httptest.NewServer(s.Handler())
	defer api.Close()
	ip := strings.TrimPrefix(router.URL, "http://")
	loginVia(t, api.URL, ip)

	resp, err := http.Get(api.URL + "/api/raw?endpoint=misystem/status")
	if err != nil {
		t.Fatalf("GET /api/raw: %v", err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 512)
	n, _ := resp.Body.Read(buf)
	if !strings.Contains(string(buf[:n]), "\"cpu\"") {
		t.Fatalf("raw 未透传原始 status: %s", string(buf[:n]))
	}
}

func TestRawWhenNotLoggedIn(t *testing.T) {
	s := newTestServer(t)
	api := httptest.NewServer(s.Handler())
	defer api.Close()
	resp, _ := http.Get(api.URL + "/api/raw?endpoint=misystem/status")
	defer resp.Body.Close()
	if resp.StatusCode != 409 {
		t.Fatalf("未登录 raw 状态码 = %d, want 409", resp.StatusCode)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/server/ -run Raw -v`
Expected: FAIL(占位 501)。

- [ ] **Step 3: 实现(追加到 handlers.go)**

```go
func (s *Server) handleRaw(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	sess := s.sess
	s.mu.Unlock()
	if sess == nil {
		writeJSON(w, 409, map[string]string{"error": "未登录"})
		return
	}
	endpoint := r.URL.Query().Get("endpoint")
	if endpoint == "" {
		writeJSON(w, 400, map[string]string{"error": "缺少 endpoint 参数"})
		return
	}
	body, err := sess.client.Raw(endpoint)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}
```

- [ ] **Step 4: 删除 server.go 中占位 handleRaw**

- [ ] **Step 5: 运行测试确认通过 + 全套**

Run: `go test ./...`
Expected: 全 PASS。

- [ ] **Step 6: Commit**

```bash
git add internal/server
git commit -m "🔎 计划二: 原始调试接口 /api/raw"
```

---

## Task 6: 前端骨架 — 登录 + 仪表盘外壳 + uPlot vendoring

**Files:**
- Create: `internal/server/web/style.css`, `internal/server/web/app.js`, `internal/server/web/vendor/uPlot.iife.min.js`, `internal/server/web/vendor/uPlot.min.css`
- Modify: `internal/server/web/index.html`(充实为真页面)

**说明:前端无自动化测试,靠浏览器手动验证。**

- [ ] **Step 1: vendoring uPlot(下载到 internal/server/web/vendor/)**

在仓库根执行(Windows PowerShell):
```powershell
mkdir internal\server\web\vendor -Force
curl.exe -L -o internal\server\web\vendor\uPlot.iife.min.js https://cdn.jsdelivr.net/npm/uplot@1.6.31/dist/uPlot.iife.min.js
curl.exe -L -o internal\server\web\vendor\uPlot.min.css  https://cdn.jsdelivr.net/npm/uplot@1.6.31/dist/uPlot.min.css
```
确认两文件非空(uPlot.iife.min.js 约 40KB+)。这是**本地 vendored**,运行时不依赖 CDN。

- [ ] **Step 2: 写 `internal/server/web/index.html`**

```html
<!DOCTYPE html>
<html lang="zh">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>MiWiFi 监控</title>
  <link rel="stylesheet" href="/vendor/uPlot.min.css">
  <link rel="stylesheet" href="/style.css">
</head>
<body>
  <!-- 登录视图 -->
  <section id="login" class="login">
    <form id="login-form" class="login-card">
      <h1>小米万兆路由器监控</h1>
      <label>路由器地址<input id="ip" value="192.168.31.1"></label>
      <label>管理密码<input id="password" type="password" autocomplete="current-password"></label>
      <button type="submit">登录</button>
      <p id="login-error" class="error"></p>
    </form>
  </section>

  <!-- 仪表盘视图 -->
  <section id="dash" class="dash" hidden>
    <header class="topbar">
      <span class="title">MiWiFi 监控</span>
      <span id="conn" class="conn">● 连接中…</span>
      <span id="uptime" class="uptime"></span>
      <span class="spacer"></span>
      <div class="mode-toggle">
        <button data-mode="live" class="active">实时</button>
        <button data-mode="history">历史</button>
      </div>
      <button id="logout">退出</button>
    </header>

    <div class="cards" id="cards"></div>

    <div class="charts">
      <div class="chart-box"><div id="chart-cpu"></div></div>
      <div class="chart-box"><div id="chart-wan"></div></div>
    </div>

    <!-- 历史时间范围(默认隐藏) -->
    <div id="ranges" class="ranges" hidden>
      <button data-sec="600">10分钟</button>
      <button data-sec="3600" class="active">1时</button>
      <button data-sec="21600">6时</button>
      <button data-sec="86400">24时</button>
      <button data-sec="604800">7天</button>
    </div>

    <table class="devices">
      <thead><tr>
        <th>设备</th><th>IP</th><th data-sort="down">下行 ↓</th><th data-sort="up">上行 ↑</th><th></th>
      </tr></thead>
      <tbody id="dev-body"></tbody>
    </table>

    <details class="debug">
      <summary>原始 JSON 调试面板</summary>
      <div class="debug-row">
        <input id="raw-endpoint" value="misystem/status">
        <button id="raw-go">请求</button>
      </div>
      <pre id="raw-out"></pre>
    </details>
  </section>

  <script src="/vendor/uPlot.iife.min.js"></script>
  <script src="/app.js"></script>
</body>
</html>
```

- [ ] **Step 3: 写 `internal/server/web/style.css`(暗色、信息密、响应式基线)**

```css
:root {
  --bg:#0e1116; --panel:#171b22; --line:#262c36; --fg:#e6edf3; --muted:#8b949e;
  --accent:#3fb6ff; --up:#ff8c42; --down:#3fb6ff; --ok:#3fb950; --err:#f85149;
}
* { box-sizing:border-box; }
body { margin:0; background:var(--bg); color:var(--fg); font:14px/1.5 system-ui,"PingFang SC","Microsoft YaHei",sans-serif; }
.login { display:grid; place-items:center; height:100vh; }
.login-card { background:var(--panel); border:1px solid var(--line); border-radius:12px; padding:28px; width:320px; display:flex; flex-direction:column; gap:14px; }
.login-card h1 { font-size:18px; margin:0 0 6px; }
.login-card label { display:flex; flex-direction:column; gap:6px; color:var(--muted); font-size:12px; }
.login-card input { background:var(--bg); border:1px solid var(--line); border-radius:8px; color:var(--fg); padding:9px 10px; }
.login-card button, .topbar button, .ranges button, .debug button { background:var(--accent); color:#04121f; border:0; border-radius:8px; padding:9px 14px; font-weight:600; cursor:pointer; }
.error { color:var(--err); font-size:12px; min-height:16px; margin:0; }

.dash { padding:14px; max-width:1200px; margin:0 auto; }
.topbar { display:flex; align-items:center; gap:12px; padding-bottom:12px; border-bottom:1px solid var(--line); flex-wrap:wrap; }
.title { font-weight:700; }
.conn { color:var(--muted); } .conn.ok { color:var(--ok); } .conn.err { color:var(--err); }
.spacer { flex:1; }
.topbar button { background:var(--panel); color:var(--fg); border:1px solid var(--line); font-weight:500; }
.mode-toggle button.active { background:var(--accent); color:#04121f; border-color:var(--accent); }

.cards { display:grid; grid-template-columns:repeat(6,1fr); gap:10px; margin:14px 0; }
.card { background:var(--panel); border:1px solid var(--line); border-radius:10px; padding:12px; }
.card .k { color:var(--muted); font-size:12px; } .card .v { font-size:22px; font-weight:700; margin-top:4px; }
.card .sub { color:var(--muted); font-size:11px; }

.charts { display:grid; grid-template-columns:1fr 1fr; gap:10px; }
.chart-box { background:var(--panel); border:1px solid var(--line); border-radius:10px; padding:8px; }
.ranges { display:flex; gap:8px; margin:10px 0; }
.ranges button { background:var(--panel); color:var(--fg); border:1px solid var(--line); }
.ranges button.active { background:var(--accent); color:#04121f; }

.devices { width:100%; border-collapse:collapse; margin-top:14px; }
.devices th, .devices td { text-align:left; padding:8px 10px; border-bottom:1px solid var(--line); }
.devices th[data-sort] { cursor:pointer; user-select:none; }
.devices td.num { font-variant-numeric:tabular-nums; }
.devices .up { color:var(--up); } .devices .down { color:var(--down); }

.debug { margin-top:18px; background:var(--panel); border:1px solid var(--line); border-radius:10px; padding:10px; }
.debug-row { display:flex; gap:8px; margin:8px 0; }
.debug-row input { flex:1; background:var(--bg); border:1px solid var(--line); border-radius:8px; color:var(--fg); padding:8px; }
.debug pre { background:var(--bg); border:1px solid var(--line); border-radius:8px; padding:10px; overflow:auto; max-height:300px; }

@media (max-width:760px) {
  .cards { grid-template-columns:repeat(2,1fr); }
  .charts { grid-template-columns:1fr; }
  .devices { display:block; overflow-x:auto; white-space:nowrap; }
}
```

- [ ] **Step 4: 写 `internal/server/web/app.js`(登录流 + 视图切换;实时/图表在 Task 7、历史/调试在 Task 8 补)**

```js
"use strict";
const $ = (s) => document.querySelector(s);

async function api(path, opts) {
  const r = await fetch(path, opts);
  return r;
}

// ---- 登录 ----
$("#login-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  $("#login-error").textContent = "";
  const ip = $("#ip").value.trim();
  const password = $("#password").value;
  const r = await api("/api/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ ip, password }),
  });
  if (!r.ok) {
    const j = await r.json().catch(() => ({}));
    $("#login-error").textContent = j.error || ("登录失败 (" + r.status + ")");
    return;
  }
  enterDashboard();
});

$("#logout").addEventListener("click", async () => {
  await api("/api/logout", { method: "POST" });
  location.reload();
});

function fmtBps(n) {
  if (n < 1024) return n + " B/s";
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + " KB/s";
  return (n / 1024 / 1024).toFixed(2) + " MB/s";
}
function fmtDur(sec) {
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60);
  return h + "h" + m + "m";
}

let started = false;
function enterDashboard() {
  $("#login").hidden = true;
  $("#dash").hidden = false;
  if (!started) { started = true; startLive(); } // Task 7 定义
}

// 进入页面时若已登录(刷新场景),直接进仪表盘
(async () => {
  const r = await api("/api/status");
  const j = await r.json().catch(() => ({}));
  if (j.connected) enterDashboard();
})();

// startLive 占位;Task 7 实现 SSE + 卡片 + 图表 + 设备表
function startLive() { /* Task 7 */ }
```

- [ ] **Step 5: 手动验证骨架**

Run: `go run ./cmd/miwifi-dashboard --serve`(浏览器应自动打开)
核对:登录页显示;输入真机密码后能进入仪表盘外壳(卡片/图表此刻为空,Task 7 补);退出能回登录页。若 `--serve` 因 embed 报错,先解决 Task 1 的 embed 路径。

- [ ] **Step 6: Commit**

```bash
git add internal/server/web
git commit -m "🎨 计划二前端: 登录页 + 仪表盘外壳 + uPlot vendoring + 暗色样式"
```

---

## Task 7: 前端实时 — KPI 卡片 + SSE + uPlot 实时曲线 + 设备表排序

**Files:**
- Modify: `internal/server/web/app.js`

**说明:浏览器手动验证。**

- [ ] **Step 1: 在 app.js 实现 `startLive`(替换占位)**

```js
// ===== 实时 =====
let cpuChart, wanChart;
const HISTORY_PTS = 150; // 滚动窗口点数(~5分钟@2s)
const t = [], cpuSeries = [], memSeries = [], wanUp = [], wanDown = [];
let sortKey = "down";

function makeChart(el, labels, colors) {
  const opts = {
    width: el.clientWidth || 540, height: 200,
    series: [{}].concat(labels.map((l, i) => ({ label: l, stroke: colors[i], width: 1.5 }))),
    axes: [{ stroke: "#8b949e" }, { stroke: "#8b949e" }],
    legend: { show: true },
  };
  return new uPlot(opts, [t], el);
}

function pushPoint(snap) {
  const now = Date.now() / 1000;
  t.push(now);
  cpuSeries.push(snap.router.cpu_pct);
  memSeries.push(snap.router.mem_pct);
  wanDown.push(snap.router.wan_down);
  wanUp.push(snap.router.wan_up);
  while (t.length > HISTORY_PTS) { t.shift(); cpuSeries.shift(); memSeries.shift(); wanUp.shift(); wanDown.shift(); }
  cpuChart.setData([t, cpuSeries, memSeries]);
  wanChart.setData([t, wanDown, wanUp]);
}

function renderCards(s) {
  const r = s.router;
  const mtGB = (r.mem_total / 1024 / 1024 / 1024).toFixed(1);
  const muGB = (r.mem_used / 1024 / 1024 / 1024).toFixed(1);
  $("#cards").innerHTML = [
    card("CPU", r.cpu_pct.toFixed(0) + "%", ""),
    card("内存", r.mem_pct.toFixed(0) + "%", muGB + " / " + mtGB + " GB"),
    card("WAN ↓", fmtBps(r.wan_down), ""),
    card("WAN ↑", fmtBps(r.wan_up), ""),
    card("在线设备", String(r.dev_count), ""),
    card("温度", r.temp == null ? "N/A" : r.temp + "℃", r.temp == null ? "此型号不提供" : ""),
  ].join("");
  $("#uptime").textContent = "运行 " + fmtDur(r.uptime);
}
function card(k, v, sub) {
  return `<div class="card"><div class="k">${k}</div><div class="v">${v}</div><div class="sub">${sub}</div></div>`;
}

function renderDevices(devs) {
  const rows = devs.slice().sort((a, b) => b[sortKey] - a[sortKey]).map((d) => `
    <tr><td>${d.name || d.mac || "—"}</td><td>${d.ip || ""}</td>
    <td class="num down">${fmtBps(d.down)}</td>
    <td class="num up">${fmtBps(d.up)}</td>
    <td><button data-mac="${d.mac}" data-name="${d.name || d.mac}">趋势</button></td></tr>`).join("");
  $("#dev-body").innerHTML = rows;
}

document.querySelectorAll(".devices th[data-sort]").forEach((th) =>
  th.addEventListener("click", () => { sortKey = th.dataset.sort; })
);

function startLive() {
  cpuChart = makeChart($("#chart-cpu"), ["CPU %", "内存 %"], ["#3fb6ff", "#3fb950"]);
  wanChart = makeChart($("#chart-wan"), ["WAN ↓ B/s", "WAN ↑ B/s"], ["#3fb6ff", "#ff8c42"]);
  cpuChart.setData([t, cpuSeries, memSeries]);
  wanChart.setData([t, wanDown, wanUp]);

  const es = new EventSource("/api/live");
  es.onmessage = (ev) => {
    const snap = JSON.parse(ev.data);
    $("#conn").textContent = "● 已连接"; $("#conn").className = "conn ok";
    renderCards(snap);
    renderDevices(snap.devices);
    if (currentMode === "live") pushPoint(snap);
  };
  es.onerror = () => { $("#conn").textContent = "● 连接中断,重连…"; $("#conn").className = "conn err"; };
}
```

> `currentMode` 在 Task 8 定义(实时/历史切换);本任务可先在 app.js 顶部加 `let currentMode = "live";` 以便编译运行。

- [ ] **Step 2: 在 app.js 顶部加 `let currentMode = "live";`(供 Task 8 切换用)**

- [ ] **Step 3: 手动验证实时**

Run: `go run ./cmd/miwifi-dashboard --serve`
核对(真机):登录后 KPI 卡片有值且每 ~2s 刷新;CPU/内存、WAN 两张曲线滚动;设备表按下行排序,点表头能改排序;在路由器上跑下载/上传时数值与曲线变化。

- [ ] **Step 4: Commit**

```bash
git add internal/server/web/app.js
git commit -m "📊 计划二前端: KPI 卡片 + SSE 实时 + uPlot 曲线 + 设备表排序"
```

---

## Task 8: 前端历史 — 实时/历史切换 + 单设备趋势 + 调试面板

**Files:**
- Modify: `internal/server/web/app.js`

**说明:浏览器手动验证。**

- [ ] **Step 1: 实现模式切换 + 历史趋势 + 设备趋势 + 调试(追加到 app.js)**

```js
// ===== 历史 + 调试 =====
let rangeSec = 3600;

document.querySelectorAll(".mode-toggle button").forEach((b) =>
  b.addEventListener("click", () => {
    document.querySelectorAll(".mode-toggle button").forEach((x) => x.classList.remove("active"));
    b.classList.add("active");
    currentMode = b.dataset.mode;
    $("#ranges").hidden = currentMode !== "history";
    if (currentMode === "history") loadHistory();
  })
);

document.querySelectorAll("#ranges button").forEach((b) =>
  b.addEventListener("click", () => {
    document.querySelectorAll("#ranges button").forEach((x) => x.classList.remove("active"));
    b.classList.add("active");
    rangeSec = Number(b.dataset.sec);
    loadHistory();
  })
);

async function fetchSeries(params) {
  const r = await fetch("/api/history?" + params);
  if (!r.ok) return [];
  return await r.json();
}

async function loadHistory() {
  const to = Math.floor(Date.now() / 1000), from = to - rangeSec;
  const cpu = await fetchSeries(`metric=cpu_pct&from=${from}&to=${to}`);
  const mem = await fetchSeries(`metric=mem_pct&from=${from}&to=${to}`);
  const dn = await fetchSeries(`metric=wan_down&from=${from}&to=${to}`);
  const upS = await fetchSeries(`metric=wan_up&from=${from}&to=${to}`);
  drawHistory(cpuChart, cpu, mem);
  drawHistory(wanChart, dn, upS);
}

function drawHistory(chart, sA, sB) {
  // 以 sA 的时间轴为基准(两序列时间戳一致,采集同源)
  const xs = sA.map((p) => p.ts);
  chart.setData([xs, sA.map((p) => p.v), sB.map((p) => p.v)]);
}

// 单设备趋势:点设备表"趋势"按钮 → 在 WAN 图上画该设备上下行历史
$("#dev-body").addEventListener("click", async (e) => {
  const btn = e.target.closest("button[data-mac]");
  if (!btn) return;
  const mac = btn.dataset.mac;
  const to = Math.floor(Date.now() / 1000), from = to - rangeSec;
  const dn = await fetchSeries(`mac=${encodeURIComponent(mac)}&field=down&from=${from}&to=${to}`);
  const upS = await fetchSeries(`mac=${encodeURIComponent(mac)}&field=up&from=${from}&to=${to}`);
  // 切到历史模式并把 WAN 图换成该设备
  currentMode = "history"; $("#ranges").hidden = false;
  drawHistory(wanChart, dn, upS);
});

// 调试面板
$("#raw-go").addEventListener("click", async () => {
  const ep = $("#raw-endpoint").value.trim();
  const r = await fetch("/api/raw?endpoint=" + encodeURIComponent(ep));
  const text = await r.text();
  try { $("#raw-out").textContent = JSON.stringify(JSON.parse(text), null, 2); }
  catch { $("#raw-out").textContent = text; }
});
```

- [ ] **Step 2: 手动验证历史 + 调试**

Run: `go run ./cmd/miwifi-dashboard --serve`(先让它 `--record` 或 `--serve` 跑一阵积累历史)
核对:切"历史"出现时间范围按钮,曲线变历史趋势;换范围曲线更新;点设备"趋势"看到该设备历史;调试面板请求 `misystem/status` 显示原始 JSON。

- [ ] **Step 3: Commit**

```bash
git add internal/server/web/app.js
git commit -m "📈 计划二前端: 实时/历史切换 + 单设备趋势 + 调试面板"
```

---

## Task 9: 发布 — 交叉编译 + README + 真机验收

**Files:**
- Modify: `README.md`

- [ ] **Step 1: 全量测试**

Run: `go test ./...`
Expected: 全 PASS。

- [ ] **Step 2: 构建(Windows 本机)**

```powershell
go build -o dist\miwifi-dashboard.exe ./cmd/miwifi-dashboard
```
(macOS 交叉编译:`CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o dist/miwifi-dashboard.exe ./cmd/miwifi-dashboard`)

- [ ] **Step 3: 真机验收清单**

双击 `dist\miwifi-dashboard.exe`(应自动开浏览器、不闪退):
- [ ] 登录页 → 输入密码 → 进仪表盘。
- [ ] KPI 卡片实时刷新(跑流量时 CPU/WAN 变化)。
- [ ] CPU/内存、WAN 两曲线滚动。
- [ ] 设备表按速度排序、可改排序、显示名称/IP/速率。
- [ ] 切历史 → 时间范围切换、趋势正确;点设备看单设备趋势。
- [ ] 调试面板能拉 `misystem/status` 原始 JSON。
- [ ] 关浏览器再开 `http://127.0.0.1:8080/` 仍在(进程常驻、持续记历史)。
- [ ] Ctrl+C 能优雅停止。

- [ ] **Step 4: 更新 README(追加"Web 仪表盘"一节)**

在 README "在 Windows 上运行" 后追加:
```markdown
### Web 仪表盘(推荐)

双击 `miwifi-dashboard.exe`(或 `miwifi-dashboard.exe --serve`)→ 自动打开浏览器到
`http://127.0.0.1:8080/` → 登录后实时看 CPU/内存/WAN/每设备网速 + 历史趋势。
进程常驻持续记录 7 天历史(浏览器关了也在记)。Ctrl+C 停止。
参数:`--addr`(默认 127.0.0.1:8080)、`--no-open`(不自动开浏览器)、`--db`/`--interval`/`--device-interval`/`--retention-days`。

温度:此型号 Web API 不提供(显示 N/A)。
```

- [ ] **Step 5: Commit**

```bash
git add README.md
git commit -m "📖 计划二: README 补充 Web 仪表盘用法 + 真机验收"
```

---

## 计划二完成标准(DoD)

- [ ] `go test ./...` 全绿(server 包各处理器 + SSE 有 httptest 覆盖)。
- [ ] 双击 exe 启动仪表盘、自动开浏览器、不闪退。
- [ ] 实时:卡片/曲线/设备表随真机数据刷新。
- [ ] 历史:时间范围切换 + 单设备趋势可用。
- [ ] 调试面板可透传原始接口。
- [ ] 仅前端新增 uPlot(vendored);后端无新第三方依赖;`CGO_ENABLED=0` 可交叉编译。

---

## 自检(对照 spec)

- **启动/双击**:Task 1(--serve/无参默认 + 自动开浏览器)覆盖 spec §3。
- **架构/复用**:Task 1-2 装配 server+collector+store+client,覆盖 spec §4。
- **接口**:login/logout/status(Task 2)、live SSE(Task 3)、history/devices(Task 4)、raw(Task 5)覆盖 spec §6。
- **前端单页总览/卡片/曲线/设备表/历史/调试**:Task 6-8 覆盖 spec §7(温度 N/A 在卡片处理)。
- **错误韧性**:登录失败 4xx、未登录 409、采集器自动重连(计划一)覆盖 spec §8。
- **测试**:后端 httptest TDD、前端手动验收覆盖 spec §9。
- **绑 127.0.0.1 / 密码不落盘 / uPlot vendored / 无构建**:Task 1/2/6 + Global Constraints 覆盖 spec §2。
