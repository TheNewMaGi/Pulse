package store

import (
	"path/filepath"
	"testing"
	"time"

	"pulse/internal/collect"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "pulse.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestRollupHourlyTotal(t *testing.T) {
	st := testStore(t)
	now := time.Now().Unix()
	now -= now % 3600 // start of this hour
	now += 600        // ten minutes in

	// Ten one minute samples, all in the same hour.
	for i := 9; i >= 0; i-- {
		smp := collect.Sample{
			TS: now - int64(i*60), CPU: float64(i), RAM: 50, Swap: 1,
			Net: map[string]collect.NetRate{
				"eth0": {RxBps: 1000, TxBps: 500, RxBytes: 60000, TxBytes: 30000},
				"wg0":  {RxBps: 10, TxBps: 5, RxBytes: 60, TxBytes: 30},
			},
		}
		if err := st.Save(smp); err != nil {
			t.Fatalf("save: %v", err)
		}
	}

	if err := st.Rollup(now + 1); err != nil {
		t.Fatalf("rollup: %v", err)
	}
	rx, tx, err := st.Totals("eth0", now-3600)
	if err != nil {
		t.Fatalf("totals: %v", err)
	}
	if rx != 10*60000 || tx != 10*30000 {
		t.Fatalf("hourly totals: rx=%v tx=%v, want %v and %v", rx, tx, 10*60000, 10*30000)
	}

	// A second run must not count the same samples again.
	if err := st.Rollup(now + 2); err != nil {
		t.Fatalf("second rollup: %v", err)
	}
	rx2, _, _ := st.Totals("eth0", now-3600)
	if rx2 != rx {
		t.Fatalf("hourly total doubled: %v then %v", rx, rx2)
	}

	// Both interfaces are counted on their own.
	wr, _, err := st.Totals("wg0", now-3600)
	if err != nil || wr != 600 {
		t.Fatalf("wg0 total: %v %v", wr, err)
	}
}

func TestFiveMinuteAverage(t *testing.T) {
	st := testStore(t)
	base := time.Now().Unix()
	base -= base % 900 // start of a 15 minute bucket

	// Four samples in one 5 minute bucket: 10, 20, 30 and 40.
	for i, cpu := range []float64{10, 20, 30, 40} {
		smp := collect.Sample{TS: base + 10 + int64(i*60), CPU: cpu, RAM: 40, Swap: 0}
		if err := st.Save(smp); err != nil {
			t.Fatalf("save: %v", err)
		}
	}
	if err := st.Rollup(base + 300); err != nil {
		t.Fatalf("rollup: %v", err)
	}

	rng, ok := ParseRange("24h")
	if !ok {
		t.Fatal("range 24h missing")
	}
	cpu, _, _, err := st.ResourceSeries(rng, base+300)
	if err != nil {
		t.Fatalf("series: %v", err)
	}
	if len(cpu) == 0 {
		t.Fatal("no 5 minute points")
	}
	last := cpu[len(cpu)-1]
	if last.V != 25 {
		t.Fatalf("5 minute average = %v, want 25", last.V)
	}
}

func TestRetentionDeletesOldRows(t *testing.T) {
	st := testStore(t)
	now := time.Now().Unix()

	old := collect.Sample{TS: now - 48*3600, CPU: 10, Net: map[string]collect.NetRate{"eth0": {RxBytes: 1}}}
	fresh := collect.Sample{TS: now, CPU: 20, Net: map[string]collect.NetRate{"eth0": {RxBytes: 1}}}
	for _, smp := range []collect.Sample{old, fresh} {
		if err := st.Save(smp); err != nil {
			t.Fatalf("save: %v", err)
		}
	}
	if err := st.Retention(now, 24, 7, 45); err != nil {
		t.Fatalf("retention: %v", err)
	}

	var n int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM samples WHERE ts < ?`, now-3600).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Fatalf("%d old rows left", n)
	}
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM samples`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("%d rows left, want 1", n)
	}
}

func TestParseRange(t *testing.T) {
	for _, key := range []string{"1h", "6h", "24h", "7d"} {
		if _, ok := ParseRange(key); !ok {
			t.Fatalf("range %q missing", key)
		}
	}
	if _, ok := ParseRange("5m"); ok {
		t.Fatal("range 5m should not exist")
	}
}
