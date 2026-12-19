package main

import (
	"fmt"
	"math"
)

// floor works out, without WebRTC, how low the delay could go on each network if the buffer held exactly what the
// network needs: enough that 1 packet in 100 comes too late, and never any stretching. It adds up parts that the
// other commands measured. It is arithmetic, not a measurement.
func floor() error {
	const send = 0.2 // ms, measured in every sweep
	fmt.Println("| network | one way, half the time | 99 of 100 packets | 10 ms packets | 5 ms | 2.5 ms | left of 50 ms at 2.5 ms |")
	fmt.Println("|---|---|---|---|---|---|---|")
	for _, p := range profiles {
		var took []float64
		for seed := range uint64(20) {
			w := p.Weather(seed, 60)
			last := 0.0
			for i, e := range w.extra {
				sent := float64(i * slotMs)
				last = max(last, sent+p.Base+e)
				if !w.lost[i] {
					took = append(took, last-sent)
				}
			}
		}
		// Frame, look-ahead of Opus low delay, send, network, and half a speaker block as long as the packet.
		total := func(frame float64) float64 { return frame + lowLook + send + quantile(took, .99) + frame/2 }
		fmt.Printf("| %s | %.1f | %.1f | %.0f | %.0f | %.0f | %.0f |\n", p.Name, quantile(took, .5), quantile(took, .99),
			math.Round(total(10)), math.Round(total(5)), math.Round(total(2.5)), 50-total(2.5))
	}
	return nil
}
