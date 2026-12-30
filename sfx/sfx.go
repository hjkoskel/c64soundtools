// Package sfx makes sound effects for one SID voice: it stores them for the player, previews them
// and can find the effect that comes closest to a recording.
package sfx

import (
	"errors"
	"fmt"

	"github.com/hjkoskel/c64soundtools/emu"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/sid"
)

// Segment is a sound with one waveform and envelope. The pitch moves by Sweep every frame while the
// gate is on.
type Segment struct {
	Wave  byte   `toml:"wave" json:"wave"` // sid.Noise, sid.Pulse, ... ; the gate bit is added
	AD    byte   `toml:"ad" json:"ad"`
	SR    byte   `toml:"sr" json:"sr"`
	Freq  uint16 `toml:"freq" json:"freq"`                       // frequency register at the start
	Sweep int    `toml:"sweep,omitempty" json:"sweep,omitempty"` // added to it every frame
	Pulse byte   `toml:"pulse,omitempty" json:"pulse,omitempty"` // pulse width / 16
	On    int    `toml:"on" json:"on"`                           // frames with the gate on, 1 to 255
	Off   int    `toml:"off,omitempty" json:"off,omitempty"`     // frames after that, 0 to 255
}

// Effect is a list of segments. An effect only takes the voice of one that is not more important.
type Effect struct {
	Name     string    `toml:"name" json:"name"`
	Priority int       `toml:"priority" json:"priority"` // 0 to 255
	Segments []Segment `toml:"segment" json:"segment"`
}

// MaxEffects is how many effects fit in one table.
const MaxEffects = 128

const segmentSize = 10

func (e Effect) check() error {
	if len(e.Segments) == 0 {
		return fmt.Errorf("sfx: effect %q has no segments", e.Name)
	}
	if e.Priority < 0 || e.Priority > 255 {
		return fmt.Errorf("sfx: effect %q: the priority must be 0 to 255", e.Name)
	}
	for i, s := range e.Segments {
		switch {
		case s.Wave&0xF0 == 0:
			return fmt.Errorf("sfx: effect %q, segment %d has no waveform", e.Name, i+1)
		case s.On < 1 || s.On > 255 || s.Off < 0 || s.Off > 255:
			return fmt.Errorf("sfx: effect %q, segment %d: the gate is on for 1 to 255 frames and then off for 0 to 255", e.Name, i+1)
		case s.Sweep < -32768 || s.Sweep > 32767:
			return fmt.Errorf("sfx: effect %q, segment %d: the sweep is too fast", e.Name, i+1)
		}
	}
	return nil
}

// Encode stores effects as sfx.s reads them: their offsets, then each one.
func Encode(effects []Effect) ([]byte, error) {
	if len(effects) == 0 || len(effects) > MaxEffects {
		return nil, fmt.Errorf("sfx: a table holds 1 to %d effects", MaxEffects)
	}
	out := make([]byte, 2*len(effects))
	for i, e := range effects {
		if err := e.check(); err != nil {
			return nil, err
		}
		out[2*i], out[2*i+1] = byte(len(out)), byte(len(out)>>8)
		out = append(out, byte(e.Priority))
		for _, s := range e.Segments {
			out = append(out, s.Wave|sid.Gate, s.AD, s.SR, byte(s.Freq), byte(s.Freq>>8), byte(s.Sweep), byte(s.Sweep>>8), s.Pulse, byte(s.On), byte(s.Off))
		}
		out = append(out, 0)
	}
	return out, nil
}

// Decode reads count effects back. Names are not stored.
func Decode(d []byte, count int) ([]Effect, error) {
	bad := errors.New("sfx: the data is damaged")
	var out []Effect
	for i := range count {
		if 2*i+1 >= len(d) {
			return nil, bad
		}
		at := int(d[2*i]) | int(d[2*i+1])<<8
		if at >= len(d) {
			return nil, bad
		}
		e := Effect{Priority: int(d[at])}
		for at++; ; at += segmentSize {
			if at >= len(d) {
				return nil, bad
			}
			if d[at] == 0 {
				break
			}
			if at+segmentSize > len(d) {
				return nil, bad
			}
			s := d[at : at+segmentSize]
			e.Segments = append(e.Segments, Segment{Wave: s[0] &^ sid.Gate, AD: s[1], SR: s[2], Freq: uint16(s[3]) | uint16(s[4])<<8,
				Sweep: int(int16(uint16(s[5]) | uint16(s[6])<<8)), Pulse: s[7], On: int(s[8]), Off: int(s[9])})
		}
		out = append(out, e)
	}
	return out, nil
}

// Frames is the length of the effect; the first frame, in which the player silences the voice, is
// not counted.
func (e Effect) Frames() int {
	n := 0
	for _, s := range e.Segments {
		n += s.On + s.Off
	}
	return n
}

// Seconds is the length on a PAL C64.
func (e Effect) Seconds() float64 { return float64(e.Frames()) / sid.PAL.FrameRate() }

// Render plays the effect the way the player does, on an otherwise silent SID.
func (e Effect) Render(sys sid.System, rate int) pcm.Sound {
	n := int(float64(e.Frames()+4) / sys.FrameRate() * float64(rate))
	return pcm.Sound{Rate: rate, Samples: e.samples(sys, rate, n)}
}

func (e Effect) samples(sys sid.System, rate, n int) []float64 {
	seg, start := -1, 0 // the segment that plays and the frame it started
	next := 1
	freq := uint16(0)
	return emu.RenderVoice(func(f int, v *emu.Voice) {
		if f == 0 {
			v.SetCtrl(0)
			v.AD, v.SR = 0, 0
			return
		}
		if f == next {
			seg++
			if seg >= len(e.Segments) {
				v.SetCtrl(0)
				next = -1
				return
			}
			s := &e.Segments[seg]
			start, next = f, f+s.On+s.Off
			freq = s.Freq
			v.AD, v.SR, v.Freq, v.PW = s.AD, s.SR, freq, uint16(s.Pulse)<<4
			v.SetCtrl(s.Wave | sid.Gate)
			return
		}
		if seg < 0 || seg >= len(e.Segments) {
			return
		}
		s := &e.Segments[seg]
		switch d := f - start; {
		case d < s.On:
			freq += uint16(s.Sweep)
			v.Freq = freq
		case d == s.On:
			v.SetCtrl(s.Wave &^ sid.Gate)
		}
	}, sys.CyclesPerFrame(), sys.Clock(), rate, n)
}

// Presets are effects to start from.
var Presets = []Effect{
	{Name: "shot", Priority: 40, Segments: []Segment{{Wave: sid.Noise, AD: 0x06, Freq: 0x5000, Sweep: -0x600, On: 9, Off: 2}}},
	{Name: "laser", Priority: 40, Segments: []Segment{{Wave: sid.Saw, AD: 0x08, Freq: 0x6000, Sweep: -0x500, On: 14, Off: 1}}},
	{Name: "explosion", Priority: 80, Segments: []Segment{{Wave: sid.Noise, SR: 0xF0, Freq: 0x2800, Sweep: -0x300, On: 5}, {Wave: sid.Noise, AD: 0x0B, Freq: 0x1000, Sweep: -0x20, On: 45, Off: 2}}},
	{Name: "hit", Priority: 50, Segments: []Segment{{Wave: sid.Noise, SR: 0xF0, Freq: 0x3000, On: 2}, {Wave: sid.Triangle, AD: 0x07, Freq: 0x0C00, Sweep: -0x100, On: 8, Off: 1}}},
	{Name: "coin", Priority: 60, Segments: []Segment{{Wave: sid.Pulse, SR: 0xF0, Freq: 0x4000, Pulse: 0x80, On: 4}, {Wave: sid.Pulse, AD: 0x0A, Freq: 0x5580, Pulse: 0x80, On: 22, Off: 1}}},
	{Name: "jump", Priority: 30, Segments: []Segment{{Wave: sid.Pulse, AD: 0x09, Freq: 0x0800, Sweep: 0x120, Pulse: 0x40, On: 13, Off: 2}}},
	{Name: "pickup", Priority: 50, Segments: []Segment{{Wave: sid.Triangle, SR: 0xF0, Freq: 0x2000, On: 3}, {Wave: sid.Triangle, SR: 0xF0, Freq: 0x2860, On: 3}, {Wave: sid.Triangle, AD: 0x09, Freq: 0x3000, On: 14, Off: 1}}},
	{Name: "alarm", Priority: 70, Segments: []Segment{{Wave: sid.Saw, SR: 0xF0, Freq: 0x1800, Sweep: 0x80, On: 14}, {Wave: sid.Saw, SR: 0xF0, Freq: 0x1F00, Sweep: -0x80, On: 14}, {Wave: sid.Saw, SR: 0xF6, Freq: 0x1800, Sweep: 0x80, On: 14, Off: 8}}},
}

// Preset finds one of Presets by name.
func Preset(name string) (Effect, bool) {
	for _, e := range Presets {
		if e.Name == name {
			return e, true
		}
	}
	return Effect{}, false
}
