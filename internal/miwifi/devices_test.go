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
