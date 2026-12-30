// Package score is the common form of music in this library: notes on tracks, with instruments and
// tempo, before anything is left out for the SID. Every reader makes one, and every later step
// starts from one.
package score

import (
	"math"
	"sort"
)

// DrumKind is a kind of percussion.
type DrumKind int

const (
	NoDrum DrumKind = iota
	Kick
	Snare
	Hat
	Tom
	Crash
)

var drumNames = []string{"", "kick", "snare", "hat", "tom", "crash"}

func (d DrumKind) String() string { return drumNames[d] }

// ParseDrum finds a drum by name; it gives false for unknown names.
func ParseDrum(s string) (DrumKind, bool) {
	for i, n := range drumNames {
		if n == s && i > 0 {
			return DrumKind(i), true
		}
	}
	return NoDrum, false
}

// Note is one note.
type Note struct {
	Track, Ins int
	Start, End int     // ticks
	Pitch      float64 // MIDI note number; 60 is the middle C
	Vel        float64 // loudness, 0 to 1
	Drum       DrumKind
	Tie        bool    // goes on from the note before on the track without a new start
	Arp        [2]int8 // extra notes of an arpeggio effect, in semitones; 0 for none
}

// Track is a channel or a MIDI track.
type Track struct{ Name string }

// Instrument describes the original sound.
type Instrument struct {
	Name    string
	Program int // General MIDI program, or -1
	Drum    DrumKind
	Tune    float64 // semitones the sample sounds above its written note, if known
	Tuned   bool    // Tune was measured with confidence
	Noisy   bool
	Bright  float64 // spectral centre in Hz, 0 if not known
	Seconds float64 // length of a sample that does not loop, 0 if it does or is not known
}

// Tempo is a change of speed.
type Tempo struct {
	Tick int
	Hz   float64 // ticks per second
}

// Score is a piece of music.
type Score struct {
	Title       string
	Tempo       []Tempo // sorted; the first is at tick 0
	Beat        int     // ticks per quarter note, 0 if not known
	Tracks      []Track
	Instruments []Instrument
	Notes       []Note // sorted by start
	End         int    // length in ticks
	Loop        int    // tick the song goes back to, or -1
}

// Sort brings the notes in order.
func (s *Score) Sort() {
	sort.SliceStable(s.Notes, func(i, j int) bool {
		a, b := s.Notes[i], s.Notes[j]
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		return a.Track < b.Track
	})
	sort.SliceStable(s.Tempo, func(i, j int) bool { return s.Tempo[i].Tick < s.Tempo[j].Tick })
}

// Seconds is the time of a tick.
func (s *Score) Seconds(tick int) float64 {
	t := 0.
	for i, c := range s.Tempo {
		if c.Tick >= tick {
			break
		}
		end := tick
		if i+1 < len(s.Tempo) {
			end = min(end, s.Tempo[i+1].Tick)
		}
		t += float64(end-c.Tick) / c.Hz
	}
	return t
}

// MaxHz is the fastest tempo.
func (s *Score) MaxHz() float64 {
	m := 0.
	for _, t := range s.Tempo {
		m = math.Max(m, t.Hz)
	}
	return m
}

// Polyphony is the largest and the average number of notes that sound together, without drums.
func (s *Score) Polyphony() (most int, average float64) {
	n := make([]int, s.End+2)
	for _, x := range s.Notes {
		if x.Drum == NoDrum && x.Start <= s.End {
			n[x.Start]++
			n[min(max(x.End, x.Start), s.End+1)]--
		}
	}
	cur, sum, on := 0, 0, 0
	for _, d := range n {
		cur += d
		most = max(most, cur)
		if cur > 0 {
			sum += cur
			on++
		}
	}
	return most, float64(sum) / float64(max(on, 1))
}

// Cut keeps the part of the score between two ticks.
func (s *Score) Cut(from, to int) *Score {
	c := *s
	c.Notes, c.Tempo, c.End, c.Loop = nil, nil, to-from, -1
	for _, n := range s.Notes {
		if n.Start >= from && n.Start < to {
			n.Start -= from
			n.End = min(n.End, to) - from
			c.Notes = append(c.Notes, n)
		}
	}
	for _, t := range s.Tempo {
		if t.Tick <= from {
			c.Tempo = []Tempo{{0, t.Hz}}
		} else if t.Tick < to {
			c.Tempo = append(c.Tempo, Tempo{t.Tick - from, t.Hz})
		}
	}
	return &c
}
