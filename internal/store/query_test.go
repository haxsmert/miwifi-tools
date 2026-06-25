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
