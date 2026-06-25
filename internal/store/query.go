package store

import (
	"database/sql"
	"fmt"

	"miwifi-tools/internal/miwifi"
)

type Point struct {
	TS int64   `json:"ts"`
	V  float64 `json:"v"`
}

// 白名单防 SQL 注入:列名不能参数化,只能枚举允许值。
var routerMetrics = map[string]bool{
	"cpu_pct": true, "mem_pct": true, "temp": true, "wan_up": true, "wan_down": true,
}
var deviceFields = map[string]bool{"up": true, "down": true}

func (s *Store) QueryRouter(metric string, from, to int64) ([]Point, error) {
	if !routerMetrics[metric] {
		return nil, fmt.Errorf("非法 metric: %q", metric)
	}
	rows, err := s.db.Query(
		fmt.Sprintf("SELECT ts, %s FROM router_metrics WHERE ts>=? AND ts<=? AND %s IS NOT NULL ORDER BY ts", metric, metric),
		from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPoints(rows)
}

func (s *Store) QueryDevice(mac, field string, from, to int64) ([]Point, error) {
	if !deviceFields[field] {
		return nil, fmt.Errorf("非法 field: %q", field)
	}
	rows, err := s.db.Query(
		fmt.Sprintf("SELECT ts, %s FROM device_metrics WHERE mac=? AND ts>=? AND ts<=? ORDER BY ts", field),
		mac, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPoints(rows)
}

func (s *Store) ListDevices() ([]miwifi.DeviceInfo, error) {
	rows, err := s.db.Query("SELECT mac, name, ip FROM devices ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []miwifi.DeviceInfo
	for rows.Next() {
		var di miwifi.DeviceInfo
		if err := rows.Scan(&di.MAC, &di.Name, &di.IP); err != nil {
			return nil, err
		}
		res = append(res, di)
	}
	return res, rows.Err()
}

func scanPoints(rows *sql.Rows) ([]Point, error) {
	var pts []Point
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.TS, &p.V); err != nil {
			return nil, err
		}
		pts = append(pts, p)
	}
	return pts, rows.Err()
}
