package miwifi

// RouterMetrics 是一次采样的路由器级指标。
type RouterMetrics struct {
	TS       int64    `json:"ts"`        // unix 秒
	CPUPct   float64  `json:"cpu_pct"`   // 0-100
	CPULoad  float64  `json:"cpu_load"`  // 原始 load(0-1)
	MemUsed  int64    `json:"mem_used"`  // 字节
	MemTotal int64    `json:"mem_total"` // 字节
	MemPct   float64  `json:"mem_pct"`   // 0-100
	Temp     *float64 `json:"temp"`      // nil = 型号未提供
	WANUp    int64    `json:"wan_up"`    // 字节/秒
	WANDown  int64    `json:"wan_down"`  // 字节/秒
	DevCount int      `json:"dev_count"`
	Uptime   int64    `json:"uptime"` // 秒
}

// DeviceMetric 是一次采样里某设备的速度。
type DeviceMetric struct {
	TS        int64  `json:"ts"`
	MAC       string `json:"mac"`
	Up        int64  `json:"up"`         // 字节/秒
	Down      int64  `json:"down"`       // 字节/秒
	UpTotal   int64  `json:"up_total"`   // 累计字节(API 提供则填,否则 0)
	DownTotal int64  `json:"down_total"`
}

// Snapshot 是一次轮询得到的完整快照。
type Snapshot struct {
	Router  RouterMetrics  `json:"router"`
	Devices []DeviceMetric `json:"devices"`
}

// DeviceInfo 是设备的静态信息(名称/IP),来自设备列表接口。
type DeviceInfo struct {
	MAC  string `json:"mac"`
	Name string `json:"name"`
	IP   string `json:"ip"`
}
