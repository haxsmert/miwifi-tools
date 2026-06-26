package collector

import (
	"context"
	"sync"
	"time"

	"miwifi-tools/internal/miwifi"
)

// Source 是采集数据来源(由 *miwifi.Client 满足)。
// 契约:Status() 每次必须返回全新分配的 *Snapshot(及其 Devices 切片);
// 采集器会就地往其中盖时间戳并经 Latest() 暴露给其他 goroutine,
// 复用/共享同一对象会造成数据竞争。*miwifi.Client 经 ParseStatus 满足此契约。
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
	src  Source
	sink Sink
	cfg  Config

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
	saveDevices := c.lastDeviceSave == 0 || now-c.lastDeviceSave >= int64(c.cfg.DevicePersist.Seconds())
	c.mu.Unlock()

	if saveDevices {
		if err := c.sink.InsertDevices(snap.Devices); err != nil {
			c.setError(err)
			return err
		}
		if infos, derr := c.src.DeviceList(); derr == nil {
			if err := c.sink.UpsertDevices(infos, now); err != nil {
				c.setError(err)
				return err
			}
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

// Run 阻塞轮询直至 ctx 取消;出错时指数退避(2× 封顶 30s,成功后归位)。
// 注意:单次 Status() 失败最长阻塞约等于 miwifi.Client 的 HTTP 超时(默认 8s),
// 故路由器断线时实际周期 ≈ max(HTTP超时, 退避等待),前几轮退避会被超时主导,这是预期行为。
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
