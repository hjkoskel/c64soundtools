package sid

import (
	"math"
	"testing"
)

func TestNotes(t *testing.T) {
	for _, s := range []System{PAL, NTSC} {
		for n := 12; n <= MaxNote; n++ {
			want := 440 * math.Pow(2, float64(n+MIDIToNote-69)/12)
			if got := RegHz(NoteReg(n, s), s); math.Abs(got/want-1) > .002 {
				t.Errorf("%v note %d: %.2f Hz, want %.2f", s, n, got, want)
			}
		}
	}
	if NoteReg(MaxNote+3, PAL) != 65535 {
		t.Error("too high a note must stay at the limit")
	}
	if f := PAL.FrameRate(); math.Abs(f-50.12) > .01 {
		t.Error(f)
	}
}
