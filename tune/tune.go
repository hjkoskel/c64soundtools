// Package tune is the C64 side of music: three voices of notes, and the compact byte format that
// the player in package player reads. FORMAT.md describes the bytes.
package tune

import (
	"errors"
	"fmt"
	"math"

	"github.com/hjkoskel/c64soundtools/sid"
)

// Kind is what an event does.
type Kind uint8

const (
	Rest Kind = iota // release the note
	Note             // start a note
	Keep             // carry on
)

// Event is one step of a voice.
type Event struct {
	Kind  Kind
	Ticks int
	Note  int     // 0 is C-0
	Ins   int     // index into Bank.Instruments
	Arp   int     // 0 for none, else 1 + index into Bank.Arps
	Drum  int     // 0 for none, else 1 + index into Bank.Drums; it interrupts the voice
	Tie   bool    // change the pitch without starting the note again
	Hz    float64 // if not 0, the new tempo in ticks per second
}

// Tune is three voices. By custom voice 0 is the melody, 1 the bass and 2 chords and drums: sound
// effects take voice 2 first, then 1.
type Tune struct {
	Name   string
	Hz     float64 // ticks per second, at most the frame rate
	Voices [3][]Event
	Loop   int // tick to go back to at the end, or -1 to stop
}

// Ticks is the length of the longest voice.
func (t *Tune) Ticks() int {
	n := 0
	for _, v := range t.Voices {
		n = max(n, ticks(v))
	}
	return n
}

// Seconds is the length, following tempo changes.
func (t *Tune) Seconds() float64 {
	hz, best := t.Hz, 0.
	type ch struct {
		at int
		hz float64
	}
	var cs []ch
	for _, v := range t.Voices {
		at := 0
		for _, e := range v {
			if e.Hz > 0 {
				cs = append(cs, ch{at, e.Hz})
			}
			at += e.Ticks
		}
		if len(cs) > 0 {
			break
		}
	}
	at := 0
	for _, c := range cs {
		best += float64(c.at-at) / hz
		at, hz = c.at, c.hz
	}
	return best + float64(t.Ticks()-at)/hz
}

func ticks(v []Event) int {
	n := 0
	for _, e := range v {
		n += e.Ticks
	}
	return n
}

// Instrument is how a voice sounds.
type Instrument struct {
	Name    string `toml:"name,omitempty" json:"name,omitempty"`
	Wave    byte   `toml:"wave" json:"wave"` // control register: sid.Pulse, sid.Saw, ... (the gate bit is added)
	AD      byte   `toml:"ad" json:"ad"`
	SR      byte   `toml:"sr" json:"sr"`
	Pulse   byte   `toml:"pulse,omitempty" json:"pulse,omitempty"`     // pulse width / 16; 0x80 is a square wave
	Sweep   byte   `toml:"sweep,omitempty" json:"sweep,omitempty"`     // pulse width change per frame
	Vibrato byte   `toml:"vibrato,omitempty" json:"vibrato,omitempty"` // low 3 bits: 0 off, 1 deep ... 7 shallow; high 4 bits: delay in 4 frames
	Attack  byte   `toml:"attack,omitempty" json:"attack,omitempty"`   // control register of the first frame, 0 for the same as Wave
	Pitch   byte   `toml:"pitch,omitempty" json:"pitch,omitempty"`     // high byte of the frequency in the first frame, 0 for the note's own
}

func (i Instrument) bytes() []byte {
	a := i.Attack
	if a != 0 {
		a |= sid.Gate
	}
	return []byte{i.Wave | sid.Gate, i.AD, i.SR, i.Pulse, i.Sweep, i.Vibrato, a, i.Pitch}
}

// Arp is a chord played as one note per frame: up to four offsets in semitones, repeated.
type Arp []int

// Drum is a short program of waveform and pitch that interrupts a voice.
type Drum struct {
	Name   string
	AD, SR byte
	Frames []DrumFrame
}

// DrumFrame is one frame of a drum.
type DrumFrame struct {
	Wave byte
	Freq byte // high byte of the frequency
}

// Bank is a set of tunes that share instruments, arpeggios, drums and repeated parts.
type Bank struct {
	Tunes       []Tune
	Instruments []Instrument
	Arps        []Arp
	Drums       []Drum
	NoParts     bool // write repeats out, for a player without MUS_PARTS
}

// Spare lists the switches of the player (see player/src/music.s) that these tunes do not need. A
// game with little memory can set them to 0.
func (b *Bank) Spare() []string {
	used := map[string]bool{"MUS_PARTS": !b.NoParts}
	for i := range b.Tunes {
		for _, v := range b.Tunes[i].ready() {
			for _, e := range v {
				used["MUS_TEMPO"] = used["MUS_TEMPO"] || e.Hz > 0
				used["MUS_ARP"] = used["MUS_ARP"] || e.Arp > 0
				used["MUS_DRUMS"] = used["MUS_DRUMS"] || e.Drum > 0
			}
		}
	}
	for _, i := range b.Instruments {
		used["MUS_VIBRATO"] = used["MUS_VIBRATO"] || i.Vibrato&7 != 0
		used["MUS_PULSE"] = used["MUS_PULSE"] || i.Sweep != 0
		used["MUS_FIRST"] = used["MUS_FIRST"] || i.Attack != 0 || i.Pitch != 0
	}
	var free []string
	for _, n := range []string{"MUS_PARTS", "MUS_TEMPO", "MUS_ARP", "MUS_DRUMS", "MUS_VIBRATO", "MUS_PULSE", "MUS_FIRST"} {
		if !used[n] {
			free = append(free, n)
		}
	}
	return free
}

// Limits of the format.
const (
	MaxInstruments = 32
	MaxArps        = 31
	headerSize     = 8
	tuneSize       = 10
)

// Stream commands. 0x00-0x5F are notes.
const (
	cOff   = 0x60
	cKeep  = 0x61
	cEnd   = 0x62
	cJump  = 0x63
	cCall  = 0x64
	cRet   = 0x65
	cCallT = 0x66
	cDrum  = 0x67
	cTempo = 0x68
	cTie   = 0x69
	cDur   = 0x80
	cIns   = 0xC0
	cArp   = 0xE0
)

// Instrument adds i to the bank unless it is there already, and gives its index.
func (b *Bank) Instrument(i Instrument) (int, error) {
	i.Wave |= sid.Gate
	for k, o := range b.Instruments {
		o.Name = i.Name
		if o == i {
			return k, nil
		}
	}
	if len(b.Instruments) == MaxInstruments {
		return 0, fmt.Errorf("tune: more than %d instruments", MaxInstruments)
	}
	b.Instruments = append(b.Instruments, i)
	return len(b.Instruments) - 1, nil
}

// Arp adds an arpeggio and gives its number for Event.Arp.
func (b *Bank) Arp(a Arp) (int, error) {
	if len(a) == 0 || len(a) > 4 {
		return 0, errors.New("tune: an arpeggio has 1 to 4 notes")
	}
next:
	for k, o := range b.Arps {
		if len(o) != len(a) {
			continue
		}
		for i := range a {
			if o[i] != a[i] {
				continue next
			}
		}
		return k + 1, nil
	}
	if len(b.Arps) == MaxArps {
		return 0, fmt.Errorf("tune: more than %d different arpeggios", MaxArps)
	}
	b.Arps = append(b.Arps, append(Arp(nil), a...))
	return len(b.Arps), nil
}

// Drum adds a drum by name and gives its number for Event.Drum.
func (b *Bank) Drum(d Drum) int {
	for k, o := range b.Drums {
		if o.Name == d.Name {
			return k + 1
		}
	}
	b.Drums = append(b.Drums, d)
	return len(b.Drums)
}

// normal is an event without the fields that do not matter for its kind.
func normal(e Event) Event {
	if e.Kind != Note {
		e.Note, e.Ins, e.Arp, e.Tie = 0, 0, 0, false
	}
	return e
}

// Normalize joins events that only prolong the one before, and drops empty ones. A tie needs a
// sounding note before it; without one it becomes a normal start.
func Normalize(v []Event) []Event {
	var out []Event
	sounding := false
	for _, e := range v {
		if e.Ticks <= 0 {
			continue
		}
		e = normal(e)
		e.Tie = e.Tie && sounding
		if e.Kind != Keep {
			sounding = e.Kind == Note
		}
		if n := len(out); n > 0 && e.Drum == 0 && e.Hz == 0 && (e.Kind == Keep || e.Kind == Rest && out[n-1].Kind == Rest) {
			out[n-1].Ticks += e.Ticks
			continue
		}
		if len(out) == 0 && e.Kind == Keep {
			e.Kind = Rest
		}
		out = append(out, e)
	}
	return out
}

// Split cuts a voice in two at a tick. A note that sounds across the cut goes on in the second part.
func Split(v []Event, at int) (a, b []Event) {
	t := 0
	for i, e := range v {
		if t+e.Ticks <= at {
			t += e.Ticks
			continue
		}
		a = append([]Event(nil), v[:i]...)
		if t < at {
			h := e
			h.Ticks = at - t
			a = append(a, h)
			k := Event{Kind: Keep, Ticks: e.Ticks - h.Ticks}
			if e.Kind == Rest {
				k.Kind = Rest
			}
			return a, append([]Event{k}, v[i+1:]...)
		}
		return a, append([]Event(nil), v[i:]...)
	}
	return append([]Event(nil), v...), nil
}

// ready gives the voices as they are stored: normalized, and equally long if the tune loops.
func (t *Tune) ready() [3][]Event {
	var out [3][]Event
	end := t.Ticks()
	for i := range t.Voices {
		v := Normalize(t.Voices[i])
		if len(v) > 0 && t.Loop >= 0 {
			if n := ticks(v); n < end {
				v = append(v, Event{Kind: Rest, Ticks: end - n})
			}
			at := 0
			for k := range v { // after going back there may be nothing to tie to
				if at >= t.Loop && v[k].Kind != Keep {
					v[k].Tie = false
					break
				}
				at += v[k].Ticks
			}
		}
		out[i] = v
	}
	return out
}

// step is the player's tempo value: the share of 65536 it adds each frame.
func step(hz float64, s sid.System) uint16 {
	return uint16(min(max(math.Round(hz/s.FrameRate()*65536), 1), 65535))
}

// Validate checks that the bank can be stored.
func (b *Bank) Validate() error {
	if len(b.Tunes) == 0 {
		return errors.New("tune: no tunes")
	}
	if len(b.Instruments) > MaxInstruments || len(b.Arps) > MaxArps {
		return errors.New("tune: too many instruments or arpeggios")
	}
	for i, a := range b.Arps {
		for _, o := range a {
			if o < -60 || o > 60 {
				return fmt.Errorf("tune: arpeggio %d reaches too far", i)
			}
		}
	}
	for _, t := range b.Tunes {
		if t.Hz <= 0 || t.Hz > 60 {
			return fmt.Errorf("tune %q: %.1f ticks per second; it must be above 0 and at most 60", t.Name, t.Hz)
		}
		used := false
		for vi, v := range t.Voices {
			for _, e := range v {
				used = true
				if e.Ticks <= 0 {
					return fmt.Errorf("tune %q voice %d: an event without length", t.Name, vi)
				}
				if e.Drum < 0 || e.Drum > len(b.Drums) {
					return fmt.Errorf("tune %q voice %d: unknown drum", t.Name, vi)
				}
				if e.Kind != Note {
					continue
				}
				if e.Note < 0 || e.Note > sid.MaxNote {
					return fmt.Errorf("tune %q voice %d: note %d is out of range", t.Name, vi, e.Note)
				}
				if e.Ins < 0 || e.Ins >= len(b.Instruments) || e.Arp < 0 || e.Arp > len(b.Arps) {
					return fmt.Errorf("tune %q voice %d: unknown instrument or arpeggio", t.Name, vi)
				}
				if e.Arp > 0 {
					for _, o := range b.Arps[e.Arp-1] {
						if n := e.Note + o; n < 0 || n > sid.MaxNote {
							return fmt.Errorf("tune %q voice %d: arpeggio note %d is out of range", t.Name, vi, n)
						}
					}
				}
			}
		}
		if !used {
			return fmt.Errorf("tune %q has no notes", t.Name)
		}
		if t.Loop >= t.Ticks() {
			return fmt.Errorf("tune %q loops to a point after its end", t.Name)
		}
	}
	return nil
}
