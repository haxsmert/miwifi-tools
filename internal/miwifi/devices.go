package miwifi

import "encoding/json"

type rawDeviceList struct {
	List []struct {
		MAC  string `json:"mac"`
		Name string `json:"name"`
		IP   []struct {
			IP string `json:"ip"`
		} `json:"ip"`
	} `json:"list"`
}

// ParseDeviceList 解析 misystem/devicelist 返回为 []DeviceInfo。
func ParseDeviceList(raw []byte) ([]DeviceInfo, error) {
	var rl rawDeviceList
	if err := json.Unmarshal(raw, &rl); err != nil {
		return nil, err
	}
	infos := make([]DeviceInfo, 0, len(rl.List))
	for _, d := range rl.List {
		ip := ""
		if len(d.IP) > 0 {
			ip = d.IP[0].IP
		}
		infos = append(infos, DeviceInfo{MAC: d.MAC, Name: d.Name, IP: ip})
	}
	return infos, nil
}
