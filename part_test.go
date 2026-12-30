package c64soundtools

import (
	"testing"
	"time"

	"github.com/hjkoskel/c64soundtools/pcm"
)

// TestEndSetsTheLengthOfAnEffect: without an end, only the first 1.5 s are used.
func TestEndSetsTheLengthOfAnEffect(t *testing.T) {
	for _, c := range []struct{ end, length, want float64 }{{0, 5, 0}, {3, 3, 3}, {60, 40, 10}} {
		e := Effect{Range: pcm.Range{End: pcm.Time(c.end * float64(time.Second))}}
		s := pcm.Sound{Rate: 1000, Samples: make([]float64, int(c.length*1000))}
		if got := e.FitOptions(s).Seconds; got != c.want { // 0 leaves it to sfx.Fit
			t.Errorf("end %v s with %v s of sound: %v s are used, want %v", c.end, c.length, got, c.want)
		}
	}
}
