package miwifi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// newFakeRouter 起一个按真实算法校验的假路由器:
//   - init_info 返回 newEncryptMode=mode(serveInitInfo=false 时不提供该接口,模拟探测不到)
//   - 登录接口用固定公钥 miwifiPublicKey + acceptAlgo 重算期望哈希,只接受匹配者(端到端验证算法)
//   - 状态接口返回 fixture
func newFakeRouter(t *testing.T, password string, mode int, serveInitInfo bool, acceptAlgo HashAlgo) *httptest.Server {
	t.Helper()
	status := string(loadFixture(t, "status.json"))
	mux := http.NewServeMux()
	if serveInitInfo {
		mux.HandleFunc("/cgi-bin/luci/api/xqsystem/init_info", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"code":0,"newEncryptMode":%d}`, mode)
		})
	}
	mux.HandleFunc("/cgi-bin/luci/web", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<script>var deviceId='AA:BB:CC:DD:EE:FF';</script>`))
	})
	mux.HandleFunc("/cgi-bin/luci/api/xqsystem/login", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		nonce := r.FormValue("nonce")
		want := HashPassword(password, miwifiPublicKey, nonce, acceptAlgo)
		if r.FormValue("username") == "admin" && nonce != "" && r.FormValue("password") == want {
			fmt.Fprint(w, `{"code":0,"token":"STOK123","url":"/cgi-bin/luci/;stok=STOK123/web/home"}`)
			return
		}
		fmt.Fprint(w, `{"code":401,"msg":"not auth"}`)
	})
	mux.HandleFunc("/cgi-bin/luci/;stok=STOK123/api/misystem/status", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(status))
	})
	return httptest.NewServer(mux)
}

// 新固件 newEncryptMode=1 → 客户端应用 SHA256 + 固定公钥,登录并取状态成功。
func TestClientLoginAndStatusSHA256(t *testing.T) {
	srv := newFakeRouter(t, "secret", 1, true, SHA256)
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

// 老固件 newEncryptMode=0 → 客户端应用 SHA1。
func TestLoginSHA1OldFirmware(t *testing.T) {
	srv := newFakeRouter(t, "pw", 0, true, SHA1)
	defer srv.Close()
	c := NewClient(srv.URL)
	if err := c.Login("pw"); err != nil {
		t.Fatalf("Login(SHA1) 失败: %v", err)
	}
	if c.stok != "STOK123" {
		t.Fatalf("stok = %q, want STOK123", c.stok)
	}
}

// init_info 探测不到时,应回退尝试另一种算法直到成功。
func TestLoginFallsBackWhenModeUnknown(t *testing.T) {
	// 不提供 init_info(探测不到→默认 SHA1 优先),但服务器只接受 SHA256 → 必须回退成功
	srv := newFakeRouter(t, "secret", 0, false, SHA256)
	defer srv.Close()
	c := NewClient(srv.URL)
	if err := c.Login("secret"); err != nil {
		t.Fatalf("回退登录失败: %v", err)
	}
	if c.stok != "STOK123" {
		t.Fatalf("stok = %q, want STOK123", c.stok)
	}
}

// 错误密码:两种算法都试过仍失败,应返回明确错误。
func TestLoginWrongPasswordFails(t *testing.T) {
	srv := newFakeRouter(t, "correct", 1, true, SHA256)
	defer srv.Close()
	c := NewClient(srv.URL)
	if err := c.Login("wrong"); err == nil {
		t.Fatal("错误密码应登录失败")
	}
}

func TestExtractStok(t *testing.T) {
	got := extractStok("/cgi-bin/luci/;stok=ABC456/web/home")
	if got != "ABC456" {
		t.Fatalf("extractStok = %q, want ABC456", got)
	}
}

func TestExtractMAC(t *testing.T) {
	if got := extractMAC(`<script>var deviceId='M1';</script>`); got != "M1" {
		t.Fatalf("extractMAC = %q, want M1", got)
	}
	if got := extractMAC(`<script>no device id here</script>`); got != "" {
		t.Fatalf("extractMAC 无 deviceId 应返回空, got %q", got)
	}
}

func TestBodyIndicatesAuthFailure(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"顶层401", `{"code":401,"msg":"x"}`, true},
		{"带空格401", `{"code": 401}`, true},
		{"嵌套401不误判", `{"code":0,"dev":[{"code":401}]}`, false},
		{"code0", `{"code":0}`, false},
		{"非JSON", `not json`, false},
		{"无code字段", `{"dev":[]}`, false},
	}
	for _, c := range cases {
		if got := bodyIndicatesAuthFailure([]byte(c.body)); got != c.want {
			t.Errorf("%s: bodyIndicatesAuthFailure(%q) = %v, want %v", c.name, c.body, got, c.want)
		}
	}
}
