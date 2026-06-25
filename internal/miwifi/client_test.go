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
