package miwifi

import (
	"encoding/json"
	"strconv"
)

// flexInt 兼容 JSON 里数字或字符串形式的整数。
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := string(b)
	if len(s) >= 2 && s[0] == '"' {
		s = s[1 : len(s)-1]
	}
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	// 可能是 "123" 或 "123.45";取整数部分。
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*f = 0
		return nil // 容错:无法解析按 0,不打断整次解析
	}
	*f = flexInt(int64(v))
	return nil
}

type rawStatus struct {
	UpSpeed     flexInt  `json:"upspeed"`
	DownSpeed   flexInt  `json:"downspeed"`
	Temperature *float64 `json:"temperature"`
	UpTime      flexInt  `json:"upTime"`
	CPU         struct {
		Load float64 `json:"load"`
	} `json:"cpu"`
	Mem struct {
		Total flexInt `json:"total"`
		Usage float64 `json:"usage"`
	} `json:"mem"`
	Count struct {
		Online int `json:"online"`
	} `json:"count"`
	Dev []struct {
		MAC       string  `json:"mac"`
		UpSpeed   flexInt `json:"upspeed"`
		DownSpeed flexInt `json:"downspeed"`
		Upload    flexInt `json:"upload"`
		Download  flexInt `json:"download"`
	} `json:"dev"`
}

// ParseStatus 解析 misystem/status 返回为 Snapshot(不含时间戳,由调用方盖戳)。
func ParseStatus(raw []byte) (*Snapshot, error) {
	var rs rawStatus
	if err := json.Unmarshal(raw, &rs); err != nil {
		return nil, err
	}
	r := RouterMetrics{
		CPULoad:  rs.CPU.Load,
		CPUPct:   rs.CPU.Load * 100,
		MemTotal: int64(rs.Mem.Total),
		MemUsed:  int64(float64(rs.Mem.Total) * rs.Mem.Usage),
		MemPct:   rs.Mem.Usage * 100,
		Temp:     rs.Temperature,
		WANUp:    int64(rs.UpSpeed),
		WANDown:  int64(rs.DownSpeed),
		DevCount: rs.Count.Online,
		Uptime:   int64(rs.UpTime),
	}
	devs := make([]DeviceMetric, 0, len(rs.Dev))
	for _, d := range rs.Dev {
		devs = append(devs, DeviceMetric{
			MAC:       d.MAC,
			Up:        int64(d.UpSpeed),
			Down:      int64(d.DownSpeed),
			UpTotal:   int64(d.Upload),
			DownTotal: int64(d.Download),
		})
	}
	return &Snapshot{Router: r, Devices: devs}, nil
}
