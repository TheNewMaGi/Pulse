// Package report builds the short server summary that Telegram receives.
package report

import (
	"fmt"
	"strings"
	"time"

	"pulse/internal/collect"
	"pulse/internal/store"
)

// Data is everything the summary shows.
type Data struct {
	Host      string
	Sample    collect.Sample
	Iface     string
	RxNow     float64 // bytes per second
	TxNow     float64
	Rx24      float64 // bytes
	Tx24      float64
	MemUsed   float64
	MemTotal  float64
	SwapUsed  float64
	SwapTotal float64
	Disk      collect.Disk
	Uptime    time.Duration
}

// Collect reads the newest values. A nil store just skips the 24 hour totals.
// want is the interface from the settings; an empty or unknown name falls back
// to the busiest interface.
func Collect(host, want string, col *collect.Collector, st *store.Store) Data {
	d := Data{Host: host}
	if smp, ok := col.Last(); ok {
		d.Sample = smp
	}
	d.MemTotal, d.MemUsed, d.SwapTotal, d.SwapUsed = collect.Memory()
	d.Disk, _ = collect.DiskUsage()
	d.Uptime = collect.Uptime()

	ifaces := col.Interfaces()
	// Use the interface from the settings when the host has it.
	for _, ifc := range ifaces {
		if ifc.Name != want {
			continue
		}
		if rate, ok := d.Sample.Net[want]; ok {
			d.Iface, d.RxNow, d.TxNow = want, rate.RxBps, rate.TxBps
		}
		break
	}
	// Otherwise use the busiest interface, so the line is not a quiet one.
	if d.Iface == "" {
		for _, ifc := range ifaces {
			rate, ok := d.Sample.Net[ifc.Name]
			if !ok {
				continue
			}
			if d.Iface == "" || rate.RxBps+rate.TxBps > d.RxNow+d.TxNow {
				d.Iface, d.RxNow, d.TxNow = ifc.Name, rate.RxBps, rate.TxBps
			}
		}
	}
	if d.Iface == "" && len(ifaces) > 0 {
		d.Iface = ifaces[0].Name
	}
	if st != nil && d.Iface != "" {
		if rx, tx, err := st.Totals(d.Iface, time.Now().Unix()-86400); err == nil {
			d.Rx24, d.Tx24 = rx, tx
		}
	}
	return d
}

// Text returns the message body: a few short lines with an icon on each one.
func Text(d Data) string {
	var b strings.Builder
	b.WriteString("🖥️ Pulse — " + d.Host + "\n")

	if d.Sample.TS > 0 {
		fmt.Fprintf(&b, "🔥 CPU %.1f%% · load %.2f / %.2f / %.2f\n",
			d.Sample.CPU, d.Sample.Load1, d.Sample.Load5, d.Sample.Load15)
	}
	if d.MemTotal > 0 {
		fmt.Fprintf(&b, "🧠 Memory %.1f%% (%s of %s)\n",
			100*d.MemUsed/d.MemTotal, gb(d.MemUsed), gb(d.MemTotal))
	}
	if d.SwapTotal > 0 {
		fmt.Fprintf(&b, "💧 Swap %.1f%% (%s of %s)\n",
			100*d.SwapUsed/d.SwapTotal, gb(d.SwapUsed), gb(d.SwapTotal))
	}
	if d.Disk.TotalBytes > 0 {
		fmt.Fprintf(&b, "💾 Disk %.1f%% (%s of %s, free %s)\n",
			d.Disk.Percent, gb(d.Disk.UsedBytes), gb(d.Disk.TotalBytes),
			gb(d.Disk.TotalBytes-d.Disk.UsedBytes))
	}
	if d.Iface != "" {
		fmt.Fprintf(&b, "🌐 %s ↓ %s ↑ %s\n", d.Iface, rate(d.RxNow), rate(d.TxNow))
		if d.Rx24 > 0 || d.Tx24 > 0 {
			fmt.Fprintf(&b, "📊 24 h ↓ %s ↑ %s\n", size(d.Rx24), size(d.Tx24))
		}
	}
	fmt.Fprintf(&b, "⏱️ Up %s\n", uptime(d.Uptime))
	return b.String()
}

func gb(v float64) string { return fmt.Sprintf("%.2f GB", v/(1<<30)) }

// size turns a byte total into MB or GB, as the page does.
func size(v float64) string {
	if v >= 1e9 {
		return fmt.Sprintf("%.2f GB", v/1e9)
	}
	return fmt.Sprintf("%.0f MB", v/1e6)
}

// rate turns bytes per second into a link speed.
func rate(bps float64) string {
	v := bps * 8 / 1e6
	if v >= 1 {
		return fmt.Sprintf("%.1f Mbps", v)
	}
	return fmt.Sprintf("%.0f kbps", v*1000)
}

func uptime(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	if days > 0 {
		return fmt.Sprintf("%d days %d h", days, hours)
	}
	if hours > 0 {
		return fmt.Sprintf("%d h", hours)
	}
	return fmt.Sprintf("%d min", int(d.Minutes()))
}
