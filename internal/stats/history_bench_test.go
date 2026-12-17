package stats

import (
	"fmt"
	"testing"
	"time"
)

func BenchmarkHistorySeries(b *testing.B) {
	h := NewHistory(10 * time.Second)
	cs := make([]Container, 32)
	for i := range cs {
		cs[i] = Container{Service: "web", Container: fmt.Sprintf("web-%d", i), CPUPercent: float64(i), MemoryBytes: uint64(100 * i)}
	}
	for i := range 24 * 360 {
		h.Add(tick(epoch.Add(time.Duration(i)*10*time.Second), "dev", 42, cs...))
	}
	now := epoch.Add(24 * time.Hour)
	for _, window := range []time.Duration{15 * time.Minute, time.Hour, 24 * time.Hour} {
		b.Run(window.String(), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				h.Series("dev", window, 0, now)
			}
		})
	}
}
