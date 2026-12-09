package report

import (
	"strings"
	"testing"

	"pulse/internal/collect"
)

func TestTextHasEmojiAndHost(t *testing.T) {
	got := Text(Data{
		Host: "vps-1", Iface: "eth0", RxNow: 1e6, TxNow: 5e5,
		MemTotal: 8 << 30, MemUsed: 4 << 30,
		Disk: collect.Disk{TotalBytes: 40 << 30, UsedBytes: 10 << 30, Percent: 25},
	})
	for _, want := range []string{"🖥️ Pulse — vps-1", "🧠 Memory", "💾 Disk", "🌐 eth0", "⏱️ Up"} {
		if !strings.Contains(got, want) {
			t.Fatalf("text does not hold %q:\n%s", want, got)
		}
	}
}
