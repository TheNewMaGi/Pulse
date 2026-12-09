// Package collect reads live metrics from /proc.
package collect

import (
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

// NetRate is one interface at one moment. RxBytes and TxBytes are the byte
// deltas since the previous sample, so a counter reset gives 0 and never a
// negative or huge value.
type NetRate struct {
	RxBps   float64 `json:"rx_bps"`
	TxBps   float64 `json:"tx_bps"`
	RxBytes float64 `json:"rx_bytes"`
	TxBytes float64 `json:"tx_bytes"`
}

type Sample struct {
	TS     int64              `json:"ts"`
	CPU    float64            `json:"cpu"`
	RAM    float64            `json:"ram"`
	Swap   float64            `json:"swap"`
	Load1  float64            `json:"load1"`
	Load5  float64            `json:"load5"`
	Load15 float64            `json:"load15"`
	Net    map[string]NetRate `json:"net"`
	Disk   Disk               `json:"disk"`
}

type Iface struct {
	Name string `json:"name"`
	Addr string `json:"ipv4"`
	Up   bool   `json:"up"`
}

type cpuTimes struct {
	total uint64
	idle  uint64
}

type netCounters struct {
	rx uint64
	tx uint64
}

type Collector struct {
	ignore []string

	mu       sync.Mutex
	prevCPU  cpuTimes
	prevNet  map[string]netCounters
	prevTS   time.Time
	last     Sample
	haveLast bool
	ifaces   []Iface
	ifaceTS  time.Time
}

func New(ignorePrefixes []string) *Collector {
	return &Collector{ignore: ignorePrefixes, prevNet: map[string]netCounters{}}
}

func (c *Collector) ignored(name string) bool {
	if name == "lo" {
		return true
	}
	for _, p := range c.ignore {
		if p != "" && p != "lo" && strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Sample reads every metric. Rates are zero on the first call because there is
// no earlier counter to compare with.
func (c *Collector) Sample(now time.Time) Sample {
	c.mu.Lock()
	defer c.mu.Unlock()

	s := Sample{TS: now.Unix(), Net: map[string]NetRate{}}

	if cur, err := readCPUTimes(); err == nil {
		if c.prevCPU.total > 0 && cur.total > c.prevCPU.total {
			dt := cur.total - c.prevCPU.total
			di := cur.idle - c.prevCPU.idle
			s.CPU = clamp(100*(1-float64(di)/float64(dt)), 0, 100)
		}
		c.prevCPU = cur
	}

	if mi, err := readMeminfo(); err == nil {
		if mi.memTotal > 0 {
			used := mi.memTotal - min(mi.memAvailable, mi.memTotal)
			s.RAM = round2(100 * float64(used) / float64(mi.memTotal))
		}
		if mi.swapTotal > 0 {
			used := mi.swapTotal - min(mi.swapFree, mi.swapTotal)
			s.Swap = round2(100 * float64(used) / float64(mi.swapTotal))
		}
	}

	if l, err := readLoad(); err == nil {
		s.Load1, s.Load5, s.Load15 = l[0], l[1], l[2]
	}

	// statfs is cheap, so the disk travels with every sample and the card can
	// move with each tick.
	if d, err := DiskUsage(); err == nil {
		s.Disk = d
	}

	counters, _ := readNetDev()
	dt := now.Sub(c.prevTS).Seconds()
	for name, cur := range counters {
		if c.ignored(name) {
			continue
		}
		var r NetRate
		if prev, ok := c.prevNet[name]; ok && dt > 0 {
			if cur.rx >= prev.rx {
				r.RxBytes = float64(cur.rx - prev.rx)
				r.RxBps = r.RxBytes / dt
			}
			if cur.tx >= prev.tx {
				r.TxBytes = float64(cur.tx - prev.tx)
				r.TxBps = r.TxBytes / dt
			}
		}
		s.Net[name] = r
	}
	c.prevNet = counters
	c.prevTS = now
	c.last = s
	c.haveLast = true
	if c.ifaceTS.IsZero() || now.Sub(c.ifaceTS) >= 10*time.Second {
		c.refreshIfaces(now)
	}
	return s
}

// Last returns a copy of the newest sample.
func (c *Collector) Last() (Sample, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.haveLast {
		return Sample{}, false
	}
	s := c.last
	s.Net = make(map[string]NetRate, len(c.last.Net))
	for k, v := range c.last.Net {
		s.Net[k] = v
	}
	return s, true
}

// Interfaces returns the newest interface list. The list is refreshed with
// every sample, so this is a read of memory, not a system call.
func (c *Collector) Interfaces() []Iface {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ifaces == nil {
		c.refreshIfaces(time.Now())
	}
	out := make([]Iface, len(c.ifaces))
	copy(out, c.ifaces)
	return out
}

// refreshIfaces must be called with the lock held. An interface change shows
// up within 10 seconds, and no request pays for the system call.
func (c *Collector) refreshIfaces(now time.Time) {
	sys, err := net.Interfaces()
	if err != nil {
		return
	}
	out := make([]Iface, 0, len(sys))
	for _, i := range sys {
		if c.ignored(i.Name) {
			continue
		}
		var addr string
		if addrs, err := i.Addrs(); err == nil {
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok {
					if v4 := n.IP.To4(); v4 != nil {
						addr = v4.String()
						break
					}
				}
			}
		}
		out = append(out, Iface{Name: i.Name, Addr: addr, Up: i.Flags&net.FlagUp != 0})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	c.ifaces = out
	c.ifaceTS = now
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}
