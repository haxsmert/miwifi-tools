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
