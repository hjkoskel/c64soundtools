package notes

import (
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hjkoskel/c64soundtools/midi"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/score"
)

// songs are recordings made from MIDI files, so the right answer is known. spikes/setup.sh gets them.
var songs = []struct {
	name, sound, notes string
	melody, bass       []string // track names
}{
	{"sea", "seadrone/seadrone64/musicsource/seasoundtrack.mp3", "seadrone/seadrone64/musicsource/seasoundtrack.mid", []string{"Trumpet", "Choir (S/A)", "Strings", "Pipe Organ", "Harp"}, []string{"Tuba"}},
	{"germany", "stuka/data/music/germany.ogg", "stuka/GERMANY.MID", []string{"trumpet", "strings (hi)"}, []string{"tuba", "strings (bass)"}},
	{"kamerad", "stuka/data/music/kamerad.ogg", "stuka/ichhatt.mid", []string{"unbenannt"}, nil},
}

type truth struct {
	sc          *score.Score
	stretch, at float64 // recording time = stretch * MIDI time + at
	n           int
}

func (u truth) roll(names []string) []Frame {
	r := make([]Frame, u.n)
	for _, n := range u.sc.Notes {
		if n.Drum != 0 || names != nil && !slices.ContainsFunc(names, func(s string) bool { return strings.HasPrefix(u.sc.Tracks[n.Track].Name, s) }) {
			continue
		}
		a, b := (u.sc.Seconds(n.Start)*u.stretch+u.at)*FrameRate, (u.sc.Seconds(n.End)*u.stretch+u.at)*FrameRate
		k := int(n.Pitch) - LowestKey
		for f := max(int(a), 0); f < min(int(b), u.n) && k >= 0 && k < keys; f++ {
			r[f][k] = 1
		}
	}
	return r
}

// align finds how the recording lies against the MIDI file. Running sums over time make every try
// cheap, so the search can be fine.
func align(h *Heard, sc *score.Score) (u truth, corr float64) {
	n := len(h.On)
	sum := make([][keys]float64, n+1)
	total := 0.
	for f := range h.On {
		for k, v := range h.On[f] {
			x := max(float64(v)-.2, 0)
			sum[f+1][k] = sum[f][k] + x
			total += x * x
		}
	}
	type span struct {
		a, b float64
		k    int
	}
	var ns []span
	for _, x := range sc.Notes {
		if k := int(x.Pitch) - LowestKey; x.Drum == 0 && k >= 0 && k < keys {
			ns = append(ns, span{sc.Seconds(x.Start), sc.Seconds(x.End), k})
		}
	}
	best := -1.
	for st := .985; st < 1.015; st += .0005 {
		for at := -4.; at < 4; at += .02 {
			ab, aa := 0., 0.
			for _, x := range ns {
				a := min(max(int((x.a*st+at)*FrameRate), 0), n)
				b := min(max(int((x.b*st+at)*FrameRate), a), n)
				ab += sum[b][x.k] - sum[a][x.k]
				aa += float64(b - a)
			}
			if c := ab / math.Sqrt(aa*total+1e-9); c > best {
				best, u = c, truth{sc, st, at, n}
			}
		}
	}
	return u, best
}

// line is the highest or lowest note of every frame, 0 for none.
func line(r []Frame, high bool) []int {
	out := make([]int, len(r))
	for f := range r {
		for k, v := range r[f] {
			if v > .3 && (out[f] == 0 || high) {
				out[f] = k + LowestKey
			}
		}
	}
	return out
}

// right is the share of frames with the right note, and with the right one in any octave, where
// there should be one.
func right(got, want []int) (exact, octave float64) {
	n := 0.
	for f, w := range want {
		if w == 0 {
			continue
		}
		n++
		if got[f] == w {
			exact++
		}
		if got[f] != 0 && (got[f]-w)%12 == 0 {
			octave++
		}
	}
	return exact / n, octave / n
}

func hear(t *testing.T, i int) (*Heard, *score.Score) {
	const dir = "../spikes/work/games/"
	a, err := os.ReadFile(dir + songs[i].sound)
	b, err2 := os.ReadFile(dir + songs[i].notes)
	if err != nil || err2 != nil {
		t.Skip("the songs are not there; spikes/setup.sh gets them")
	}
	s, err := pcm.Decode(a)
	if err != nil {
		t.Fatal(err)
	}
	h, err := Listen(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := midi.Read(b)
	if err != nil {
		t.Fatal(err)
	}
	return h, sc
}

// TestSongs checks how much of three real songs is found.
func TestSongs(t *testing.T) {
	want := []struct{ melody, bass, beat float64 }{{.45, .9, 0}, {.85, .9, 75.1}, {.95, 0, 119.9}}
	for i, s := range songs {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			h, sc := hear(t, i)
			u, _ := align(h, sc)
			if math.Abs(u.stretch-1) > .002 {
				t.Errorf("time runs %.4f times as fast", u.stretch)
			}
			_, mel := right(h.melody(53, 96, .21), line(u.roll(s.melody), true))
			bass := 0.
			if s.bass != nil {
				_, bass = right(h.bass(.3), line(u.roll(s.bass), false))
			}
			out, rep, err := h.Score(Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("melody %.0f %%, bass %.0f %% of the time right (in any octave); %+v; %d notes", 100*mel, 100*bass, rep, len(out.Notes))
			if mel < want[i].melody || bass < want[i].bass {
				t.Error("worse than before")
			}
			if b := want[i].beat; b == 0 && !rep.Free || b > 0 && (rep.Free || math.Abs(rep.BPM/b-1) > .01) {
				t.Errorf("want %.1f beats per minute", b)
			}
		})
	}
}

// TestTune writes down a synthetic tune whose notes and tempo are known.
func TestTune(t *testing.T) {
	const rate, bpm = 22050, 100.
	melody := []int{67, 69, 71, 72, 74, 72, 71, 69, 67, 71, 74, 79, 76, 74, 72, 71}
	low := []int{43, 48, 50, 43}
	beat := 60. / bpm
	s := pcm.Sound{Rate: rate, Samples: make([]float64, int(17*beat*rate))}
	add := func(key int, at, length, vol float64) {
		hz := 440 * math.Pow(2, float64(key-69)/12)
		for i := range int(length * rate) {
			x := float64(i) / rate
			v := 0.
			for h := 1.; h < 8; h++ {
				v += math.Sin(2*math.Pi*hz*h*x) / h / h
			}
			s.Samples[int(at*rate)+i] += vol * v * min(x/.005, 1) * math.Exp(-2*x) * min((length-x)/.02, 1)
		}
	}
	for i, k := range melody {
		add(k, float64(i)*beat+.2, beat*.95, .3)
	}
	for i, k := range low {
		add(k, float64(i)*4*beat+.2, beat*3.9, .4)
	}
	h, err := Listen(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	sc, rep, err := h.Score(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(rep.BPM/bpm-1) > .01 || rep.Free {
		t.Errorf("%+v, want %.0f beats per minute", rep, bpm)
	}
	var got []int
	for _, n := range sc.Notes {
		if n.Track == 0 {
			got = append(got, int(n.Pitch))
			if n.Start%beatTicks != 0 {
				t.Errorf("note %d starts at tick %d, not on a beat", len(got), n.Start)
			}
		}
	}
	if !slices.Equal(got, melody) {
		t.Errorf("melody %v, want %v", got, melody)
	}
	roots := map[int]bool{}
	for _, n := range sc.Notes {
		if n.Track == 1 {
			roots[int(n.Pitch)] = true
		}
	}
	for _, k := range low {
		if !roots[k] {
			t.Errorf("bass note %d is missing", k)
		}
	}
}
