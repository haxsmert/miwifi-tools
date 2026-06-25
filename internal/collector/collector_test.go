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
	routers   []miwifi.RouterMetrics
	devs      []miwifi.DeviceMetric
	infos     []miwifi.DeviceInfo
	upsertErr error
}

func (f *fakeSink) InsertRouter(m miwifi.RouterMetrics) error { f.routers = append(f.routers, m); return nil }
func (f *fakeSink) InsertDevices(ms []miwifi.DeviceMetric) error {
	f.devs = append(f.devs, ms...)
	return nil
}
func (f *fakeSink) UpsertDevices(is []miwifi.DeviceInfo, ts int64) error {
	if f.upsertErr != nil {
		return f.upsertErr
	}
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
	if len(sink.infos) != 1 || sink.infos[0].MAC != "A" {
		t.Fatalf("UpsertDevices 未被正确调用: %+v", sink.infos)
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

func TestUpsertErrorPropagates(t *testing.T) {
	src := &fakeSrc{snap: sampleSnap(), devs: []miwifi.DeviceInfo{{MAC: "A"}}}
	sink := &fakeSink{upsertErr: errors.New("db down")}
	c := New(src, sink, Config{Interval: time.Second, DevicePersist: time.Second})
	if err := c.PollOnce(1000); err == nil {
		t.Fatal("UpsertDevices 出错时 PollOnce 应返回错误")
	}
}
