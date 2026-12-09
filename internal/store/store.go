// Package store keeps history in one SQLite file.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "modernc.org/sqlite"

	"pulse/internal/collect"
)

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS samples (
  ts     INTEGER PRIMARY KEY,
  cpu    REAL NOT NULL,
  ram    REAL NOT NULL,
  swap   REAL NOT NULL,
  load1  REAL NOT NULL DEFAULT 0,
  load5  REAL NOT NULL DEFAULT 0,
  load15 REAL NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS net_samples (
  ts    INTEGER NOT NULL,
  iface TEXT NOT NULL,
  rx    REAL NOT NULL,   -- bytes per second
  tx    REAL NOT NULL,
  rxb   REAL NOT NULL,   -- bytes in this interval
  txb   REAL NOT NULL,
  PRIMARY KEY (ts, iface)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS samples_5m (
  ts   INTEGER PRIMARY KEY,
  cpu  REAL NOT NULL,
  ram  REAL NOT NULL,
  swap REAL NOT NULL
);
CREATE TABLE IF NOT EXISTS net_5m (
  ts    INTEGER NOT NULL,
  iface TEXT NOT NULL,
  rx    REAL NOT NULL,
  tx    REAL NOT NULL,
  PRIMARY KEY (ts, iface)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS net_hourly (
  iface    TEXT NOT NULL,
  hour     INTEGER NOT NULL,
  rx_bytes REAL NOT NULL,
  tx_bytes REAL NOT NULL,
  PRIMARY KEY (iface, hour)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS net_hourly_hour ON net_hourly(hour);
`

func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, err
		}
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(NORMAL)&_pragma=journal_size_limit(8388608)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer, no lock churn
	s := &Store{db: db}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Save writes one sample and its per-interface rates.
func (s *Store) Save(smp collect.Sample) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(
		`INSERT OR REPLACE INTO samples (ts, cpu, ram, swap, load1, load5, load15) VALUES (?,?,?,?,?,?,?)`,
		smp.TS, smp.CPU, smp.RAM, smp.Swap, smp.Load1, smp.Load5, smp.Load15)
	if err != nil {
		return err
	}
	if len(smp.Net) > 0 {
		stmt, err := tx.Prepare(`INSERT OR REPLACE INTO net_samples (ts, iface, rx, tx, rxb, txb) VALUES (?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for name, r := range smp.Net {
			if _, err := stmt.Exec(smp.TS, name, r.RxBps, r.TxBps, r.RxBytes, r.TxBytes); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Point is one chart value.
type Point struct {
	T int64   `json:"t"`
	V float64 `json:"v"`
}

// Range maps a UI range to a bucket size and the table to read.
type Range struct {
	Key      string
	Duration time.Duration
	Step     int64
	Table    string
}

var ranges = map[string]Range{
	"1h":  {"1h", time.Hour, 60, "samples"},
	"6h":  {"6h", 6 * time.Hour, 300, "samples_5m"},
	"24h": {"24h", 24 * time.Hour, 900, "samples_5m"},
	"7d":  {"7d", 7 * 24 * time.Hour, 7200, "samples_5m"},
}

func ParseRange(key string) (Range, bool) {
	r, ok := ranges[key]
	return r, ok
}

func (s *Store) ResourceSeries(r Range, now int64) (cpu, ram, swap []Point, err error) {
	q := fmt.Sprintf(
		`SELECT ts-(ts%%?) AS b, AVG(cpu), AVG(ram), AVG(swap) FROM %s WHERE ts >= ? GROUP BY b ORDER BY b`, r.Table)
	rows, err := s.db.Query(q, r.Step, now-r.Duration.Milliseconds()/1000)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	capHint := int(r.Duration/(time.Duration(r.Step)*time.Second)) + 2
	cpu, ram, swap = make([]Point, 0, capHint), make([]Point, 0, capHint), make([]Point, 0, capHint)
	for rows.Next() {
		var b int64
		var c, m, sw float64
		if err := rows.Scan(&b, &c, &m, &sw); err != nil {
			return nil, nil, nil, err
		}
		cpu = append(cpu, Point{b, round(c)})
		ram = append(ram, Point{b, round(m)})
		swap = append(swap, Point{b, round(sw)})
	}
	return cpu, ram, swap, rows.Err()
}

func (s *Store) NetSeries(r Range, iface string, now int64) (rx, tx []Point, err error) {
	table := r.Table
	if table == "samples" {
		table = "net_samples"
	} else {
		table = "net_5m"
	}
	q := fmt.Sprintf(
		`SELECT ts-(ts%%?) AS b, AVG(rx), AVG(tx) FROM %s WHERE iface = ? AND ts >= ? GROUP BY b ORDER BY b`, table)
	rows, err := s.db.Query(q, r.Step, iface, now-r.Duration.Milliseconds()/1000)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	capHint := int(r.Duration/(time.Duration(r.Step)*time.Second)) + 2
	rx, tx = make([]Point, 0, capHint), make([]Point, 0, capHint)
	for rows.Next() {
		var b int64
		var a, u float64
		if err := rows.Scan(&b, &a, &u); err != nil {
			return nil, nil, err
		}
		// bytes per second to Mbps
		rx = append(rx, Point{b, round(a * 8 / 1e6)})
		tx = append(tx, Point{b, round(u * 8 / 1e6)})
	}
	return rx, tx, rows.Err()
}

type Hour struct {
	T   int64   `json:"t"`
	Rx  float64 `json:"rx_mb"`
	Tx  float64 `json:"tx_mb"`
}

// Hourly returns the last 24 hourly buckets for one interface, oldest first.
// Missing hours are zero so the chart always has 24 points.
func (s *Store) Hourly(iface string, now int64) ([]Hour, error) {
	first := now - now%3600 - 23*3600
	rows, err := s.db.Query(
		`SELECT hour, rx_bytes, tx_bytes FROM net_hourly WHERE iface = ? AND hour >= ? ORDER BY hour`, iface, first)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	got := map[int64]Hour{}
	for rows.Next() {
		var h int64
		var rx, tx float64
		if err := rows.Scan(&h, &rx, &tx); err != nil {
			return nil, err
		}
		got[h] = Hour{h, round(rx / 1e6), round(tx / 1e6)} // MB
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Hour, 0, 24)
	for i := int64(0); i < 24; i++ {
		h := first + i*3600
		if v, ok := got[h]; ok {
			out = append(out, v)
		} else {
			out = append(out, Hour{T: h})
		}
	}
	return out, nil
}

// Totals sums hourly bytes from since (unix seconds) to now.
func (s *Store) Totals(iface string, since int64) (rx, tx float64, err error) {
	err = s.db.QueryRow(
		`SELECT COALESCE(SUM(rx_bytes),0), COALESCE(SUM(tx_bytes),0) FROM net_hourly WHERE iface = ? AND hour >= ?`,
		iface, since).Scan(&rx, &tx)
	return rx, tx, err
}

// Rollup builds the 5 minute averages and adds new byte totals to the hourly
// buckets. The last hour is rebuilt every run, so a partial bucket is fine.
func (s *Store) Rollup(now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Rebuild the newest buckets only. A gap in the data (a restart) is
	// filled from what is still kept, once.
	from := now - 900
	if last, ok, err := metaInt(tx, "rollup_ts"); err != nil {
		return err
	} else if !ok || last < from {
		from = now - 86400
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO samples_5m (ts, cpu, ram, swap)
		SELECT ts-(ts%300), AVG(cpu), AVG(ram), AVG(swap) FROM samples
		WHERE ts >= ? AND ts < ? GROUP BY 1`, from, now); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO net_5m (ts, iface, rx, tx)
		SELECT ts-(ts%300), iface, AVG(rx), AVG(tx) FROM net_samples
		WHERE ts >= ? AND ts < ? GROUP BY 1,2`, from, now); err != nil {
		return err
	}

	last, ok, err := metaInt(tx, "hourly_ts")
	if err != nil {
		return err
	}
	switch {
	case !ok:
		last = now - 86400 // first run: count what is still kept
	case last > now:
		last = now // clock moved back: skip rows already counted
	}
	if _, err := tx.Exec(`INSERT INTO net_hourly (iface, hour, rx_bytes, tx_bytes)
		SELECT iface, ts-(ts%3600), SUM(rxb), SUM(txb) FROM net_samples
		WHERE ts > ? AND ts <= ? GROUP BY 1,2
		ON CONFLICT(iface, hour) DO UPDATE SET
		  rx_bytes = net_hourly.rx_bytes + excluded.rx_bytes,
		  tx_bytes = net_hourly.tx_bytes + excluded.tx_bytes`, last, now); err != nil {
		return err
	}
	if err := setMeta(tx, "hourly_ts", now); err != nil {
		return err
	}
	if err := setMeta(tx, "rollup_ts", now); err != nil {
		return err
	}
	return tx.Commit()
}

// Retention deletes rows past the configured age. It runs in one transaction
// so SQLite commits and syncs once, not five times.
func (s *Store) Retention(now int64, rawHours, fiveMinDays, hourlyDays int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []struct {
		sql string
		cut int64
	}{
		{`DELETE FROM samples WHERE ts < ?`, now - int64(rawHours)*3600},
		{`DELETE FROM net_samples WHERE ts < ?`, now - int64(rawHours)*3600},
		{`DELETE FROM samples_5m WHERE ts < ?`, now - int64(fiveMinDays)*86400},
		{`DELETE FROM net_5m WHERE ts < ?`, now - int64(fiveMinDays)*86400},
		{`DELETE FROM net_hourly WHERE hour < ?`, now - int64(hourlyDays)*86400},
	} {
		if _, err := tx.Exec(q.sql, q.cut); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// Give the free pages back to the disk after big deletes.
	_, err = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// Bytes is a byte pair for one interface.
type Bytes struct {
	Rx float64
	Tx float64
}

// InterfaceTotals sums hourly bytes for every interface in one query.
func (s *Store) InterfaceTotals(since int64) (map[string]Bytes, error) {
	rows, err := s.db.Query(
		`SELECT iface, SUM(rx_bytes), SUM(tx_bytes) FROM net_hourly WHERE hour >= ? GROUP BY iface`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Bytes{}
	for rows.Next() {
		var name string
		var rx, tx float64
		if err := rows.Scan(&name, &rx, &tx); err != nil {
			return nil, err
		}
		out[name] = Bytes{Rx: rx, Tx: tx}
	}
	return out, rows.Err()
}

func metaInt(tx *sql.Tx, key string) (int64, bool, error) {
	var v string
	err := tx.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, false, nil
	}
	return n, true, nil
}

func setMeta(tx *sql.Tx, key string, value int64) error {
	_, err := tx.Exec(`INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, strconv.FormatInt(value, 10))
	return err
}

func round(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}
