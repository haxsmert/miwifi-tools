package miwifi

import (
	"encoding/json"
	"strconv"
	"strings"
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

// parseMemSize 解析形如 "2GB"/"512MB"/"1024KB" 或纯数字(字节)的内存大小为字节数。
// 无法解析时返回 0(容错,不打断解析)。
func parseMemSize(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	up := strings.ToUpper(s)
	mult := int64(1)
	switch {
	case strings.HasSuffix(up, "GB"):
		mult, up = 1024*1024*1024, strings.TrimSuffix(up, "GB")
	case strings.HasSuffix(up, "MB"):
		mult, up = 1024*1024, strings.TrimSuffix(up, "MB")
	case strings.HasSuffix(up, "KB"):
		mult, up = 1024, strings.TrimSuffix(up, "KB")
	case strings.HasSuffix(up, "B"):
		up = strings.TrimSuffix(up, "B")
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(up), 64)
	if err != nil {
		return 0
	}
	return int64(v * float64(mult))
}

type rawStatus struct {
	Temperature *float64 `json:"temperature"`
	UpTime      flexInt  `json:"upTime"`
	CPU         struct {
		Load float64 `json:"load"`
	} `json:"cpu"`
	Mem struct {
		Total string  `json:"total"` // 可能带单位,如 "2GB"
		Usage float64 `json:"usage"`
	} `json:"mem"`
	WAN struct {
		UpSpeed   flexInt `json:"upspeed"`
		DownSpeed flexInt `json:"downspeed"`
	} `json:"wan"`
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

	// 温度:该接口 temperature 可能恒为 0(此型号无真实温感)。0/缺失一律视为
	// 无读数,Temp 留 nil,如实留空、不伪造 0℃。
	var temp *float64
	if rs.Temperature != nil && *rs.Temperature > 0 {
		temp = rs.Temperature
	}

	memTotal := parseMemSize(rs.Mem.Total)
	r := RouterMetrics{
		CPULoad:  rs.CPU.Load,
		CPUPct:   rs.CPU.Load * 100,
		MemTotal: memTotal,
		MemUsed:  int64(float64(memTotal) * rs.Mem.Usage),
		MemPct:   rs.Mem.Usage * 100,
		Temp:     temp,
		WANUp:    int64(rs.WAN.UpSpeed),
		WANDown:  int64(rs.WAN.DownSpeed),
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
