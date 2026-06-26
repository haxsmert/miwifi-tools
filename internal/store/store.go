package store

import (
	"database/sql"

	"miwifi-tools/internal/miwifi"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS router_metrics (
  ts INTEGER NOT NULL,
  cpu_pct REAL, cpu_load REAL,
  mem_used INTEGER, mem_total INTEGER, mem_pct REAL,
  temp REAL,
  wan_up INTEGER, wan_down INTEGER,
  dev_count INTEGER, uptime INTEGER
);
CREATE INDEX IF NOT EXISTS idx_router_ts ON router_metrics(ts);

CREATE TABLE IF NOT EXISTS device_metrics (
  ts INTEGER NOT NULL,
  mac TEXT NOT NULL,
  up INTEGER, down INTEGER,
  up_total INTEGER, down_total INTEGER
);
CREATE INDEX IF NOT EXISTS idx_dev_mac_ts ON device_metrics(mac, ts);
CREATE INDEX IF NOT EXISTS idx_dev_ts ON device_metrics(ts);

CREATE TABLE IF NOT EXISTS devices (
  mac TEXT PRIMARY KEY,
  name TEXT, ip TEXT,
  first_seen INTEGER, last_seen INTEGER
);
`

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) InsertRouter(m miwifi.RouterMetrics) error {
	var temp interface{}
	if m.Temp != nil {
		temp = *m.Temp
	}
	_, err := s.db.Exec(
		`INSERT INTO router_metrics(ts,cpu_pct,cpu_load,mem_used,mem_total,mem_pct,temp,wan_up,wan_down,dev_count,uptime)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		m.TS, m.CPUPct, m.CPULoad, m.MemUsed, m.MemTotal, m.MemPct, temp, m.WANUp, m.WANDown, m.DevCount, m.Uptime,
	)
	return err
}

func (s *Store) InsertDevices(ms []miwifi.DeviceMetric) error {
	if len(ms) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO device_metrics(ts,mac,up,down,up_total,down_total) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, m := range ms {
		if _, err := stmt.Exec(m.TS, m.MAC, m.Up, m.Down, m.UpTotal, m.DownTotal); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpsertDevices(infos []miwifi.DeviceInfo, ts int64) error {
	if len(infos) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
		INSERT INTO devices(mac,name,ip,first_seen,last_seen) VALUES(?,?,?,?,?)
		ON CONFLICT(mac) DO UPDATE SET name=excluded.name, ip=excluded.ip, last_seen=excluded.last_seen`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, di := range infos {
		if _, err := stmt.Exec(di.MAC, di.Name, di.IP, ts, ts); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// Prune 删除 ts < before 的所有时序行,返回删除总行数。devices 表不清理(保留名称映射)。
func (s *Store) Prune(before int64) (int64, error) {
	var total int64
	for _, tbl := range []string{"router_metrics", "device_metrics"} {
		res, err := s.db.Exec("DELETE FROM "+tbl+" WHERE ts < ?", before)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}
