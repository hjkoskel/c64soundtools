// Package sid holds the facts about the C64 and its sound chip that the other packages share:
// clocks, note frequencies, envelope times and the sound of one voice.
package sid

import "math"

// System is a C64 video standard. It decides the clock and with it every pitch and tempo.
type System int

const (
	PAL System = iota
	NTSC
)

func (s System) String() string {
	if s == NTSC {
		return "NTSC"
	}
	return "PAL"
}

// Clock is the CPU and SID clock in Hz.
func (s System) Clock() float64 {
	if s == NTSC {
		return 1022727
	}
	return 985248
}

// CyclesPerFrame is the length of one screen frame in clock cycles.
func (s System) CyclesPerFrame() int {
	if s == NTSC {
		return 263 * 65
	}
	return 312 * 63
}

// FrameRate is the number of screen frames per second.
func (s System) FrameRate() float64 { return s.Clock() / float64(s.CyclesPerFrame()) }

// Chip is a SID version.
type Chip int

const (
	MOS6581 Chip = iota
	MOS8580
)

func (c Chip) String() string {
	if c == MOS8580 {
		return "8580"
	}
	return "6581"
}

// Bits of a voice's control register.
const (
	Gate     = 0x01
	Sync     = 0x02
	Ring     = 0x04
	Test     = 0x08
	Triangle = 0x10
	Saw      = 0x20
	Pulse    = 0x40
	Noise    = 0x80
)

// MaxNote is the highest note number of a tune, A#7. Note 0 is C-0 (MIDI note 12).
const MaxNote = 94

// MIDIToNote is the difference between MIDI note numbers and the note numbers of a tune.
const MIDIToNote = 12

// Hz is the frequency of a MIDI note number, which may have a fraction.
func Hz(midi float64) float64 { return 440 * math.Pow(2, (midi-69)/12) }

// MIDI is the note number, with a fraction, of a frequency.
func MIDI(hz float64) float64 { return 69 + 12*math.Log2(hz/440) }

// FreqReg is the frequency register for hz, limited to what the chip can do.
func FreqReg(hz float64, s System) uint16 {
	v := math.Round(hz * (1 << 24) / s.Clock())
	return uint16(min(max(v, 0), 65535))
}

// RegHz is the frequency of a register value.
func RegHz(reg uint16, s System) float64 { return float64(reg) * s.Clock() / (1 << 24) }

// NoteReg is the frequency register for a tune's note number.
func NoteReg(note int, s System) uint16 { return FreqReg(Hz(float64(note+MIDIToNote)), s) }

// AttackSeconds and DecaySeconds are the times of the 16 envelope settings: a full rise, and a
// full fall for both decay and release.
var AttackSeconds = [16]float64{.002, .008, .016, .024, .038, .056, .068, .080, .1, .25, .5, .8, 1, 3, 5, 8}

// DecaySeconds is three times AttackSeconds.
func DecaySeconds(i int) float64 { return 3 * AttackSeconds[i&15] }

// NearestAttack is the setting closest to a time, compared as a ratio.
func NearestAttack(sec float64) int { return nearest(sec) }

// NearestDecay is the decay or release setting closest to a time.
func NearestDecay(sec float64) int { return nearest(sec / 3) }

func nearest(sec float64) int {
	if sec <= AttackSeconds[0] {
		return 0
	}
	best, bd := 0, math.Inf(1)
	for i, a := range AttackSeconds {
		if d := math.Abs(math.Log(sec / a)); d < bd {
			best, bd = i, d
		}
	}
	return best
}
