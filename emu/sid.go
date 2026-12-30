// Package emu is a small C64 for listening and checking: a 6502, a SID and just enough of the rest
// to run music players. It is made for previews and tests; VICE and real machines have the last word.
package emu

import (
	"math"

	"github.com/hjkoskel/c64soundtools/sid"
)

// Voice is one SID voice.
type Voice struct {
	Freq, PW     uint16
	Ctrl, AD, SR byte

	acc     uint32 // 24 bits
	noise   uint32 // 23 bits
	msbRose bool
	env     int
	attack  bool
	hold    bool // reached zero, stays there
	rate    int  // counts cycles up to the rate period; wraps at 15 bits as in the chip
	exp     int
}

var ratePeriod = [16]int{9, 32, 63, 95, 149, 220, 267, 313, 392, 977, 1954, 3126, 3907, 11720, 19532, 31251}

// SetCtrl writes the control register; the gate bit starts and releases the envelope.
func (v *Voice) SetCtrl(b byte) {
	if b&sid.Gate != 0 && v.Ctrl&sid.Gate == 0 {
		v.attack, v.hold = true, false
	}
	if b&sid.Gate == 0 && v.Ctrl&sid.Gate != 0 {
		v.attack = false
	}
	if b&sid.Test != 0 {
		v.acc = 0
		v.noise = 0x7FFFF8
	}
	v.Ctrl = b
}

// Env is the envelope level, 0 to 255.
func (v *Voice) Env() int { return v.env }

// period is the number of cycles between two steps of the envelope.
func (v *Voice) period() int {
	switch {
	case v.attack:
		return ratePeriod[v.AD>>4]
	case v.Ctrl&sid.Gate != 0:
		return ratePeriod[v.AD&15]
	}
	return ratePeriod[v.SR&15]
}

// clock runs the voice for n cycles; n must be at most 8.
func (v *Voice) clock(n int) {
	v.msbRose = false
	if v.Ctrl&sid.Test == 0 {
		old := v.acc
		v.acc = (old + uint32(v.Freq)*uint32(n)) & 0xFFFFFF
		v.msbRose = old&0x800000 == 0 && v.acc&0x800000 != 0
		if old&0x080000 == 0 && v.acc&0x080000 != 0 {
			v.noise = (v.noise<<1 | (v.noise>>22^v.noise>>17)&1) & 0x7FFFFF
		}
	}
	sustain := int(v.SR>>4) * 17
	p, was := v.period(), v.rate
	v.rate += n
	if was < p && v.rate >= p {
		v.rate -= p
		v.step(sustain)
	} else if v.rate >= 0x8000 { // the "ADSR bug": a shorter period was missed
		v.rate -= 0x8000
	}
}

func (v *Voice) step(sustain int) {
	// The counter wraps around in both directions, as in the chip: a gate that closes before the
	// first step of the attack leaves a loud note, not silence.
	if v.attack {
		v.exp = 0
		if v.hold {
			return
		}
		v.env = (v.env + 1) & 255
		v.attack = v.env != 255
		v.hold = v.env == 0
		return
	}
	v.exp++
	if v.exp < expPeriod(v.env) || v.hold {
		return
	}
	v.exp = 0
	if v.Ctrl&sid.Gate != 0 && v.env == sustain {
		return
	}
	v.env = (v.env - 1) & 255
	v.hold = v.env == 0
}

func expPeriod(env int) int {
	switch {
	case env > 93:
		return 1
	case env > 54:
		return 2
	case env > 26:
		return 4
	case env > 14:
		return 8
	case env > 6:
		return 16
	}
	return 30
}

// wave is the 12-bit output of the waveform generator; prev is the voice that modulates this one.
func (v *Voice) wave(prev *Voice) int {
	w := v.Ctrl >> 4
	if w == 0 {
		return -1
	}
	out := 0xFFF
	if w&1 != 0 {
		m := v.acc
		if v.Ctrl&sid.Ring != 0 && prev != nil {
			m ^= prev.acc
		}
		t := int(v.acc >> 11 & 0xFFF)
		if m&0x800000 != 0 {
			t ^= 0xFFF
		}
		out &= t &^ 1
	}
	if w&2 != 0 {
		out &= int(v.acc >> 12)
	}
	if w&4 != 0 && v.Ctrl&sid.Test == 0 && int(v.acc>>12) < int(v.PW&0xFFF) {
		out = 0
	}
	if w&8 != 0 {
		n := v.noise
		out &= int(n>>20&1<<11 | n>>18&1<<10 | n>>14&1<<9 | n>>11&1<<8 | n>>9&1<<7 | n>>5&1<<6 | n>>3&1<<5 | n&1<<4)
	}
	return out
}

// Levels of the output stage at full volume, in 16-bit sample units. They follow what VICE's reSID
// gives for voices held at the top and bottom of their range (see spikes/digi-level).
type levels struct{ base, low, high float64 }

var chipLevels = [2]levels{
	sid.MOS6581: {9506, -1870, 6906},
	sid.MOS8580: {-1474, -4100, 2876},
}

// SID is the whole chip.
type SID struct {
	Chip   sid.Chip
	V      [3]Voice
	Reg    [32]byte
	last   [3]int // last waveform output, held while no waveform is selected
	bp, lp float64
	fc, q  float64
	dc     float64
	out    float64
	dcSet  bool
	k      struct{ hp, lp float64 }
	step   int
}

// NewSID makes a chip that is silent.
func NewSID(chip sid.Chip, sys sid.System) *SID {
	s := &SID{Chip: chip, step: 4}
	for i := range s.V {
		s.V[i].noise = 0x7FFFF8
		s.V[i].hold = true
	}
	dt := float64(s.step) / sys.Clock()
	s.k.hp = 1 - math.Exp(-2*math.Pi*16*dt)
	s.k.lp = 1 - math.Exp(-2*math.Pi*15000*dt)
	s.setFilter()
	return s
}

// Write sets register r (0 to 24).
func (s *SID) Write(r int, b byte) {
	r &= 31
	s.Reg[r] = b
	if r < 21 {
		v := &s.V[r/7]
		switch r % 7 {
		case 0:
			v.Freq = v.Freq&0xFF00 | uint16(b)
		case 1:
			v.Freq = v.Freq&0xFF | uint16(b)<<8
		case 2:
			v.PW = v.PW&0xF00 | uint16(b)
		case 3:
			v.PW = v.PW&0xFF | uint16(b&15)<<8
		case 4:
			v.SetCtrl(b)
		case 5:
			v.AD = b
		case 6:
			v.SR = b
		}
		return
	}
	s.setFilter()
}

// Read gives the readable registers: the output and envelope of voice 3.
func (s *SID) Read(r int) byte {
	switch r & 31 {
	case 0x1B:
		return byte(max(s.V[2].wave(&s.V[1]), 0) >> 4)
	case 0x1C:
		return byte(s.V[2].env)
	}
	return 0
}

func (s *SID) setFilter() {
	c := float64(int(s.Reg[0x15]&7) | int(s.Reg[0x16])<<3)
	hz := 30 + 5.8*c
	if s.Chip == sid.MOS6581 { // rough shape of a typical 6581: flat, then steep, then flat
		hz = 220 + 17000/(1+math.Exp(-(c-1350)/170))
	}
	s.fc = min(2*math.Sin(math.Pi*hz*float64(s.step)/1e6), .9)
	s.q = 1.4 - 1.05*float64(s.Reg[0x17]>>4)/15
}

// clock runs the chip for one step and gives the output level.
func (s *SID) clock() float64 {
	for i := range s.V {
		s.V[i].clock(s.step)
	}
	for i := range s.V { // hard sync
		if s.V[i].Ctrl&sid.Sync != 0 && s.V[(i+2)%3].msbRose {
			s.V[i].acc = 0
		}
	}
	l := chipLevels[s.Chip]
	mix, in := 0., 0.
	route := s.Reg[0x17]
	for i := range s.V {
		w := s.V[i].wave(&s.V[(i+2)%3])
		if w < 0 {
			w = s.last[i]
		}
		s.last[i] = w
		o := (l.low + (l.high-l.low)*float64(w)/4095) * float64(s.V[i].env) / 255
		if route>>i&1 != 0 {
			in += o
		} else if i != 2 || s.Reg[0x18]&0x80 == 0 {
			mix += o
		}
	}
	hp := in - s.lp - s.q*s.bp
	s.bp += s.fc * hp
	s.lp += s.fc * s.bp
	mode := s.Reg[0x18]
	if mode&0x10 != 0 {
		mix += s.lp
	}
	if mode&0x20 != 0 {
		mix += s.bp
	}
	if mode&0x40 != 0 {
		mix += hp
	}
	x := (mix + l.base) * float64(mode&15) / 15
	if !s.dcSet {
		s.dc, s.dcSet = x, true
	}
	s.dc += s.k.hp * (x - s.dc)
	s.out += s.k.lp * (x - s.dc - s.out)
	return s.out
}

// RenderVoice plays a single voice on its own, for fitting sounds to it: before each frame of the
// given number of cycles, set is called to change the voice. The result has rate samples a second.
func RenderVoice(set func(frame int, v *Voice), frameCycles int, clock float64, rate, samples int) []float64 {
	v := Voice{noise: 0x7FFFF8, hold: true}
	out := make([]float64, samples)
	const step = 8
	per := clock / float64(rate)
	at, frame, next := 0, 0, 0
	last := 0
	for i := range out {
		sum, n := 0, 0
		for until := int(math.Ceil(per * float64(i+1))); at < until; {
			if at >= next {
				set(frame, &v)
				frame++
				next += frameCycles
			}
			// most steps change only the phase: do those in one go, up to the next of the envelope
			many := (min(until, next) - at + step - 1) / step
			var quiet int
			if p := v.period(); v.rate < p {
				quiet = (p - v.rate + step - 1) / step
			} else {
				quiet = (0x8000 - v.rate + step - 1) / step
			}
			if many < quiet && v.simple() {
				var w int
				w, last = v.glide(many, step)
				sum += (w - 2048*many) * v.env
				v.rate += many * step
				at += many * step
				n += many
				continue
			}
			v.clock(step)
			at += step
			w := v.wave(nil)
			if w < 0 {
				w = last
			}
			last = w
			sum += (w - 2048) * v.env
			n++
		}
		if n > 0 {
			out[i] = float64(sum) / float64(2048*255*n)
		}
	}
	return out
}

// simple tells whether glide knows the waveform.
func (v *Voice) simple() bool {
	switch v.Ctrl &^ sid.Gate {
	case sid.Triangle, sid.Saw, sid.Pulse, sid.Noise:
		return true
	}
	return false
}

// glide does n steps of a single waveform while the envelope stands still. It gives the sum of the
// levels and the last one.
func (v *Voice) glide(n, step int) (sum, w int) {
	acc, by := v.acc, uint32(v.Freq)*uint32(step)
	switch v.Ctrl &^ sid.Gate {
	case sid.Triangle:
		for range n {
			acc = (acc + by) & 0xFFFFFF
			w = int(acc >> 11 & 0xFFF)
			if acc&0x800000 != 0 {
				w ^= 0xFFF
			}
			w &^= 1
			sum += w
		}
	case sid.Saw:
		for range n {
			acc = (acc + by) & 0xFFFFFF
			w = int(acc >> 12)
			sum += w
		}
	case sid.Pulse:
		pw := uint32(v.PW & 0xFFF)
		for range n {
			acc = (acc + by) & 0xFFFFFF
			w = 0
			if acc>>12 >= pw {
				w = 0xFFF
			}
			sum += w
		}
	case sid.Noise:
		w = v.wave(nil)
		for range n {
			old := acc
			acc = (acc + by) & 0xFFFFFF
			if old&0x080000 == 0 && acc&0x080000 != 0 {
				v.noise = (v.noise<<1 | (v.noise>>22^v.noise>>17)&1) & 0x7FFFFF
				w = v.wave(nil)
			}
			sum += w
		}
		v.acc = acc
		return sum, w
	}
	// the noise generator runs all the time, too
	for a := v.acc; n > 0; n-- {
		b := (a + by) & 0xFFFFFF
		if a&0x080000 == 0 && b&0x080000 != 0 {
			v.noise = (v.noise<<1 | (v.noise>>22^v.noise>>17)&1) & 0x7FFFFF
		}
		a = b
	}
	v.acc = acc
	return sum, w
}
