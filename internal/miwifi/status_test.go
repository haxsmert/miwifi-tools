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
	// mem.total="2GB" → 2147483648 字节
	const wantMemTotal int64 = 2147483648
	if r.MemTotal != wantMemTotal {
		t.Errorf("MemTotal = %v, want %v", r.MemTotal, wantMemTotal)
	}
	if r.MemPct != 25 {
		t.Errorf("MemPct = %v, want 25", r.MemPct)
	}
	// 2147483648 * 0.25 = 536870912
	const wantMemUsed int64 = 536870912
	if r.MemUsed != wantMemUsed {
		t.Errorf("MemUsed = %v, want %v", r.MemUsed, wantMemUsed)
	}
	if r.Temp == nil || *r.Temp != 52 {
		t.Errorf("Temp = %v, want 52", r.Temp)
	}
	// WAN 速率来自 wan 子对象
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
	// 第二条 "Others" 用纯数字字段(非字符串),flexInt 应正确解析
	d1 := snap.Devices[1]
	if d1.UpTotal != 100 || d1.DownTotal != 200 {
		t.Errorf("dev1(数字字段) = %+v, want UpTotal=100 DownTotal=200", d1)
	}
}

// 温度字段缺失时应为 nil,不报错。
func TestParseStatusNoTemp(t *testing.T) {
	raw := []byte(`{"code":0,"cpu":{"load":0.1},"mem":{"total":"100","usage":0.5},"count":{"online":1},"dev":[]}`)
	snap, err := ParseStatus(raw)
	if err != nil {
		t.Fatalf("报错: %v", err)
	}
	if snap.Router.Temp != nil {
		t.Errorf("Temp 应为 nil, 实际 %v", *snap.Router.Temp)
	}
}

// 温度读数为 0(此型号无真实温感)时,如实留空 nil,不伪造 0℃。
func TestParseStatusTempZero(t *testing.T) {
	raw := []byte(`{"code":0,"temperature":0,"cpu":{"load":0.1},"mem":{"total":"2GB","usage":0.5},"count":{"online":1},"dev":[]}`)
	snap, err := ParseStatus(raw)
	if err != nil {
		t.Fatalf("报错: %v", err)
	}
	if snap.Router.Temp != nil {
		t.Errorf("温度为 0 时 Temp 应为 nil, 实际 %v", *snap.Router.Temp)
	}
}

func TestParseMemSize(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"2GB", 2147483648},
		{"512MB", 536870912},
		{"1024KB", 1048576},
		{"1073741824", 1073741824}, // 纯数字(字节)
		{"", 0},
		{"garbage", 0},
	}
	for _, c := range cases {
		if got := parseMemSize(c.in); got != c.want {
			t.Errorf("parseMemSize(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}
