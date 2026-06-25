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
	const wantMemUsed int64 = 440401 // 1048576 * 0.42 截断为整数
	if r.MemUsed != wantMemUsed {
		t.Errorf("MemUsed = %v, want %v", r.MemUsed, wantMemUsed)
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
