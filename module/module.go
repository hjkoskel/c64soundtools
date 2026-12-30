// Package module reads tracker music: ProTracker MOD (and its relatives with more channels) and
// Scream Tracker 3 S3M. The song is played tick by tick, so that slides, delays, cuts and jumps end
// up as plain notes.
package module

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/hjkoskel/c64soundtools/dsp"
	"github.com/hjkoskel/c64soundtools/score"
)

// Options choose a part of the song.
type Options struct {
	First, Last int // positions in the order list to play; Last 0 means to the end
}

type sample struct {
	name               string
	data               []float64
	loopStart, loopEnd int // no loop if loopEnd is 0
	volume             float64
	rate               float64 // samples per second at the middle C
}

type cell struct {
	note, ins int // note: MIDI number, 0 none, -1 off
	vol       int // -1 none
	eff       effect
	par       int
}

type song struct {
	title        string
	s3m          bool
	channels     int
	speed, tempo int
	orders       []int      // -1 skips, -2 ends the song
	patterns     [][][]cell // rows of channels
	samples      []sample   // index 0 is empty
}

type effect int

const (
	none effect = iota
	arpeggio
	slideUp
	slideDown
	toneSlide
	vibrato
	toneVolume
	vibratoVolume
	volumeSlide
	setVolume
	offset
	jump
	breakRow
	setSpeed
	setTempo
	fineUp
	fineDown
	fineVolumeUp
	fineVolumeDown
	retrigger
	cut
	delay
	loopRow
	patternDelay
)

// Is tells whether the data looks like a module this package can read.
func Is(d []byte) bool { return isS3M(d) || modChannels(d) > 0 }

func isS3M(d []byte) bool { return len(d) > 0x60 && string(d[0x2C:0x30]) == "SCRM" }

func modChannels(d []byte) int {
	if len(d) < 1084 {
		return 0
	}
	switch t := string(d[1080:1084]); {
	case t == "M.K.", t == "M!K!", t == "FLT4", t == "4CHN", t == "N.T.":
		return 4
	case t == "6CHN":
		return 6
	case t == "8CHN", t == "OCTA", t == "CD81", t == "FLT8":
		return 8
	case t[2:] == "CH" && t[0] >= '1' && t[0] <= '3' && t[1] >= '0' && t[1] <= '9':
		return int(t[0]-'0')*10 + int(t[1]-'0')
	}
	return 0
}

// Read makes a score of a module. Tracks are its channels, instruments its samples.
func Read(d []byte, o Options) (*score.Score, error) {
	s, err := parse(d)
	if err != nil {
		return nil, err
	}
	return s.play(o)
}

func parse(d []byte) (*song, error) {
	switch {
	case isS3M(d):
		return readS3M(d)
	case modChannels(d) > 0:
		return readMOD(d, modChannels(d))
	}
	return nil, errors.New("module: not a MOD (31 samples) or S3M file")
}

// Positions is the length of the order list, up to the mark that ends the song: what Options count.
func Positions(d []byte) (int, error) {
	s, err := parse(d)
	if err != nil {
		return 0, err
	}
	if i := slices.Index(s.orders, -2); i >= 0 {
		return i, nil
	}
	return len(s.orders), nil
}

func text(b []byte) string {
	var r []rune
	for _, c := range b {
		if c == 0 {
			break
		}
		if c < 32 || c > 126 {
			c = ' '
		}
		r = append(r, rune(c))
	}
	return strings.TrimSpace(string(r))
}

func readMOD(d []byte, ch int) (*song, error) {
	s := &song{title: text(d[:20]), channels: ch, speed: 6, tempo: 125, samples: make([]sample, 32)}
	be := func(a int) int { return int(d[a])<<8 | int(d[a+1]) }
	n := 0
	for _, p := range d[952:1080] {
		n = max(n, int(p)+1)
	}
	for _, p := range d[952 : 952+min(int(d[950]), 128)] {
		s.orders = append(s.orders, int(p))
	}
	at := 1084
	for range n {
		var pat [][]cell
		for range 64 {
			row := make([]cell, ch)
			for c := range row {
				if at+4 > len(d) {
					return nil, errors.New("module: mod: the file is cut short in the patterns")
				}
				b := d[at : at+4]
				at += 4
				x := cell{ins: int(b[0]&0xF0 | b[2]>>4), vol: -1, par: int(b[3])}
				if per := int(b[0]&15)<<8 | int(b[1]); per > 0 {
					x.note = int(math.Round(60 + 12*math.Log2(428/float64(per))))
				}
				x.modEffect(int(b[2] & 15))
				row[c] = x
			}
			pat = append(pat, row)
		}
		s.patterns = append(s.patterns, pat)
	}
	for i := 1; i <= 31; i++ { // samples may be cut short, and stray bytes may follow them
		h := 20 + (i-1)*30
		size := be(h+22) * 2
		x := sample{name: text(d[h : h+22]), volume: float64(min(d[h+25], 64)) / 64}
		fine := int(d[h+24] & 15)
		if fine > 7 {
			fine -= 16
		}
		x.rate = 3546895. / 428 * math.Pow(2, float64(fine)/96)
		if rs, rl := be(h+26)*2, be(h+28)*2; rl > 2 && rs+rl <= size+2 {
			x.loopStart, x.loopEnd = rs, min(rs+rl, size)
		}
		for _, b := range d[min(at, len(d)):min(at+size, len(d))] {
			x.data = append(x.data, float64(int8(b))/128)
		}
		x.loopEnd = min(x.loopEnd, len(x.data))
		at += size
		s.samples[i] = x
	}
	return s, nil
}

func (x *cell) modEffect(e int) {
	p := x.par
	lo := p & 15
	switch e {
	case 0:
		if p != 0 {
			x.eff = arpeggio
		}
	case 1:
		x.eff = slideUp
	case 2:
		x.eff = slideDown
	case 3:
		x.eff = toneSlide
	case 4:
		x.eff = vibrato
	case 5:
		x.eff = toneVolume
	case 6:
		x.eff = vibratoVolume
	case 9:
		x.eff = offset
	case 10:
		x.eff = volumeSlide
	case 11:
		x.eff = jump
	case 12:
		x.eff = setVolume
	case 13:
		x.eff, x.par = breakRow, p>>4*10+lo
	case 15:
		if p >= 32 {
			x.eff = setTempo
		} else if p > 0 {
			x.eff = setSpeed
		}
	case 14:
		x.par = lo
		switch p >> 4 {
		case 1:
			x.eff = fineUp
		case 2:
			x.eff = fineDown
		case 6:
			x.eff = loopRow
		case 9:
			x.eff = retrigger
		case 10:
			x.eff = fineVolumeUp
		case 11:
			x.eff = fineVolumeDown
		case 12:
			x.eff = cut
		case 13:
			x.eff = delay
		case 14:
			x.eff = patternDelay
		}
	}
}

func readS3M(d []byte) (*song, error) {
	short := errors.New("module: s3m: the file is cut short")
	le := func(a int) int {
		if a+1 >= len(d) {
			return 0
		}
		return int(d[a]) | int(d[a+1])<<8
	}
	s := &song{title: text(d[:28]), s3m: true, speed: int(d[0x31]), tempo: int(d[0x32])}
	if s.speed == 0 {
		s.speed = 6
	}
	if s.tempo < 32 {
		s.tempo = 125
	}
	no, ni, np := le(0x20), le(0x22), le(0x24)
	signed := le(0x2A) == 1
	chmap := [32]int{}
	for i := range 32 {
		chmap[i] = -1
		if d[0x40+i] < 16 {
			chmap[i] = s.channels
			s.channels++
		}
	}
	if 0x60+no+2*(ni+np) > len(d) {
		return nil, short
	}
	for _, p := range d[0x60 : 0x60+no] {
		switch p {
		case 254:
			s.orders = append(s.orders, -1)
		case 255:
			s.orders = append(s.orders, -2)
		default:
			s.orders = append(s.orders, int(p))
		}
	}
	s.samples = make([]sample, ni+1)
	for i := range ni {
		h := le(0x60+no+2*i) * 16
		if h+0x50 > len(d) {
			return nil, short
		}
		x := sample{name: text(d[h+0x30 : h+0x4C]), volume: float64(min(d[h+0x1C], 64)) / 64, rate: float64(le(h+0x20) | le(h+0x22)<<16)}
		if x.rate == 0 {
			x.rate = 8363
		}
		if x.name == "" {
			x.name = text(d[h+1 : h+13])
		}
		if d[h] == 1 {
			at := (int(d[h+0x0D])<<16 | le(h+0x0E)) * 16
			n := le(h+0x10) | le(h+0x12)<<16
			fl := d[h+0x1F]
			for k := range n {
				var v float64
				if fl&4 != 0 {
					if at+2*k+1 >= len(d) {
						break
					}
					w := le(at + 2*k)
					if !signed {
						w ^= 0x8000
					}
					v = float64(int16(w)) / 32768
				} else {
					if at+k >= len(d) {
						break
					}
					b := d[at+k]
					if !signed {
						b ^= 0x80
					}
					v = float64(int8(b)) / 128
				}
				x.data = append(x.data, v)
			}
			if fl&1 != 0 {
				x.loopStart, x.loopEnd = le(h+0x14)|le(h+0x16)<<16, min(le(h+0x18)|le(h+0x1A)<<16, len(x.data))
				if x.loopStart >= x.loopEnd {
					x.loopEnd = 0
				}
			}
		}
		s.samples[i+1] = x
	}
	for i := range np {
		pat := make([][]cell, 64)
		for r := range pat {
			pat[r] = make([]cell, s.channels)
			for c := range pat[r] {
				pat[r][c].vol = -1
			}
		}
		s.patterns = append(s.patterns, pat)
		at := le(0x60+no+2*ni+2*i) * 16
		if at == 0 {
			continue
		}
		at += 2
		for r := 0; r < 64; {
			if at >= len(d) {
				return nil, short
			}
			b := d[at]
			at++
			if b == 0 {
				r++
				continue
			}
			x := cell{vol: -1}
			get := func() int {
				if at >= len(d) {
					return 0
				}
				at++
				return int(d[at-1])
			}
			if b&32 != 0 {
				n := get()
				x.ins = get()
				if n == 254 {
					x.note = -1
				} else if n < 254 {
					x.note = 12*(n>>4) + n&15 + 12
				}
			}
			if b&64 != 0 {
				x.vol = min(get(), 64)
			}
			if b&128 != 0 {
				e := get()
				x.par = get()
				x.s3mEffect(e)
			}
			if c := chmap[b&31]; c >= 0 {
				pat[r][c] = x
			}
		}
	}
	return s, nil
}

func (x *cell) s3mEffect(e int) {
	m := map[int]effect{1: setSpeed, 2: jump, 3: breakRow, 4: volumeSlide, 5: slideDown, 6: slideUp, 7: toneSlide,
		8: vibrato, 10: arpeggio, 11: vibratoVolume, 12: toneVolume, 15: offset, 17: retrigger, 20: setTempo, 21: vibrato}
	x.eff = m[e]
	p := x.par
	switch {
	case e == 3:
		x.par = p>>4*10 + p&15
	case e == 17:
		x.par = p & 15
	case e == 20 && p < 32:
		x.eff = none
	case e == 19:
		x.par = p & 15
		x.eff = map[int]effect{11: loopRow, 12: cut, 13: delay, 14: patternDelay}[p>>4]
	}
}

// chan state while playing
type channel struct {
	ins          int
	period       float64 // sounding pitch without vibrato
	target       float64
	vol          float64
	toneSpeed    float64
	mem          [32]int // last parameters, for effects that remember them
	open         int     // index of the sounding note, or -1
	pos          float64 // in the sample
	away         int     // ticks since the pitch left the note
	loopRow, rep int
}

func (s *song) play(o Options) (*score.Score, error) {
	sc := &score.Score{Title: s.title, Loop: -1, Beat: 4 * s.speed, Tempo: []score.Tempo{{Tick: 0, Hz: float64(s.tempo) * .4}}}
	for c := range s.channels {
		sc.Tracks = append(sc.Tracks, score.Track{Name: fmt.Sprintf("channel %d", c+1)})
	}
	for _, x := range s.samples {
		sc.Instruments = append(sc.Instruments, x.describe())
	}
	// periods: one scale for all, 428 at the middle C as on the Amiga (S3M counts four times finer)
	unit := 1.
	if s.s3m {
		unit = .25
	}
	periodOf := func(note float64) float64 { return 428 * math.Pow(2, (60-note)/12) }
	noteOf := func(p float64) float64 { return 60 + 12*math.Log2(428/p) }

	ch := make([]channel, s.channels)
	for i := range ch {
		ch[i].open = -1
	}
	speed, tempo, tick := s.speed, s.tempo, 0
	end := func(c *channel) {
		if c.open >= 0 {
			n := &sc.Notes[c.open]
			n.End = max(tick, n.Start)
			c.open = -1
		}
	}
	begin := func(ci int, tie bool) {
		c := &ch[ci]
		end(c)
		if c.vol <= 0 || c.ins <= 0 || c.ins >= len(s.samples) || len(s.samples[c.ins].data) == 0 {
			return
		}
		c.open = len(sc.Notes)
		c.away = 0
		sc.Notes = append(sc.Notes, score.Note{Track: ci, Ins: c.ins, Start: tick, End: -1,
			Pitch: noteOf(c.period), Vel: c.vol, Tie: tie, Drum: sc.Instruments[c.ins].Drum})
	}
	strike := func(ci int, x cell) {
		c := &ch[ci]
		if x.ins > 0 && x.ins < len(s.samples) {
			c.ins = x.ins
			c.vol = s.samples[x.ins].volume
		}
		if x.note > 0 {
			c.period, c.pos = periodOf(float64(x.note)), 0
			if x.eff == offset {
				c.pos = float64(x.par * 256)
			}
		}
		if x.vol >= 0 {
			c.vol = float64(x.vol) / 64
		}
		if x.eff == setVolume {
			c.vol = float64(min(x.par, 64)) / 64
		}
		if x.note > 0 {
			begin(ci, false)
		}
	}

	last := len(s.orders)
	if o.Last > 0 {
		last = min(o.Last, last)
	}
	seen := map[[2]int]int{}
	const longest = 1 << 20
	for ord, row := o.First, 0; ord < last && tick < longest; {
		p := s.orders[ord]
		if p == -2 {
			break
		}
		if p < 0 || p >= len(s.patterns) {
			ord++
			continue
		}
		looping := false
		for i := range ch {
			looping = looping || ch[i].rep > 0
		}
		if at, ok := seen[[2]int{ord, row}]; ok && !looping {
			sc.Loop = at
			break
		} else if !ok {
			seen[[2]int{ord, row}] = tick
		}
		cells := s.patterns[p][row]
		nextOrd, nextRow := ord, row+1
		hold := 0
		for ci := range cells { // effects for the whole song
			x := &cells[ci]
			switch x.eff {
			case setSpeed:
				if x.par > 0 {
					speed = x.par
				}
			case setTempo:
				if x.par != tempo {
					tempo = x.par
					if n := len(sc.Tempo); sc.Tempo[n-1].Tick == tick {
						sc.Tempo = sc.Tempo[:n-1]
					}
					sc.Tempo = append(sc.Tempo, score.Tempo{Tick: tick, Hz: float64(tempo) * .4})
				}
			case jump:
				nextOrd, nextRow = x.par, 0
			case breakRow:
				if nextOrd == ord {
					nextOrd = ord + 1
				}
				nextRow = x.par & 63
			case loopRow:
				c := &ch[ci]
				if x.par == 0 {
					c.loopRow = row
				} else if c.rep == 0 {
					c.rep = x.par
					nextRow = c.loopRow
				} else if c.rep--; c.rep > 0 {
					nextRow = c.loopRow
				}
			case patternDelay:
				hold = max(hold, x.par)
			}
		}
		for t := range speed * (1 + hold) {
			for ci := range cells {
				x, c := cells[ci], &ch[ci]
				if x.par != 0 {
					c.mem[x.eff] = x.par
				} else if s.s3m && x.eff != none || x.eff == toneSlide || x.eff == vibrato {
					x.par = c.mem[x.eff]
				}
				tone := x.eff == toneSlide || x.eff == toneVolume
				wait := 0
				if x.eff == delay {
					wait = x.par
				}
				switch {
				case t == wait && x.note == -1:
					end(c)
				case t == wait && tone && c.open >= 0:
					if x.note > 0 {
						c.target = periodOf(float64(x.note))
					}
					if x.ins > 0 && x.ins < len(s.samples) {
						c.vol = s.samples[x.ins].volume
					}
					if x.vol >= 0 {
						c.vol = float64(x.vol) / 64
					}
				case t == wait:
					strike(ci, x)
				}
				if t == 0 && x.eff == toneSlide && x.par > 0 {
					c.toneSpeed = float64(x.par) * 4 * unit
					if !s.s3m {
						c.toneSpeed = float64(x.par)
					}
				}
				s.tickEffect(c, x, t, unit)
				if x.eff == arpeggio && t == 0 && c.open >= 0 {
					n := &sc.Notes[c.open]
					if tick-n.Start < 2*speed {
						n.Arp = [2]int8{int8(x.par >> 4), int8(x.par & 15)}
					}
				}
				if x.eff == retrigger && x.par > 0 && t > 0 && t%x.par == 0 && c.ins > 0 {
					c.pos = 0
					begin(ci, false)
				}
				if x.eff == cut && t == x.par {
					c.vol = 0
				}
				if c.open < 0 {
					if c.vol > 0 && x.vol > 0 && x.note == 0 && t == 0 && c.pos > 0 { // faded in again
						begin(ci, false)
					}
					continue
				}
				if c.vol <= 0 {
					end(c)
					continue
				}
				// a lasting change of pitch makes a new, tied note
				n := &sc.Notes[c.open]
				if d := noteOf(c.period) - n.Pitch; math.Abs(d) >= .6 {
					c.away++
					moving := tone && c.target > 0 && c.period != c.target || x.eff == slideUp || x.eff == slideDown
					if !moving || c.away >= 6 {
						if n.Start == tick {
							n.Pitch = noteOf(c.period)
							c.away = 0
						} else {
							begin(ci, true)
							if c.open >= 0 && moving {
								sc.Notes[c.open].Pitch = math.Round(sc.Notes[c.open].Pitch)
							}
						}
					}
				} else {
					c.away = 0
				}
				// a sample that does not loop ends the note
				sm := &s.samples[c.ins]
				c.pos += sm.rate * 428 / c.period / (float64(tempo) * .4)
				if sm.loopEnd == 0 && c.pos >= float64(len(sm.data)) {
					tick++
					end(c)
					tick--
				}
			}
			tick++
		}
		if nextRow >= 64 {
			nextOrd, nextRow = ord+1, 0
		}
		if nextOrd != ord {
			for i := range ch {
				ch[i].loopRow, ch[i].rep = 0, 0
			}
			if nextOrd < ord && nextOrd < o.First {
				break
			}
		}
		ord, row = nextOrd, nextRow
	}
	for i := range ch {
		end(&ch[i])
	}
	sc.End = tick
	keep := sc.Notes[:0]
	for _, n := range sc.Notes {
		if n.End > n.Start {
			keep = append(keep, n)
		}
	}
	sc.Notes = keep
	if len(sc.Notes) == 0 {
		return nil, errors.New("module: no notes")
	}
	sc.Sort()
	return sc, nil
}

// tickEffect moves pitch and volume.
func (s *song) tickEffect(c *channel, x cell, t int, unit float64) {
	p := float64(x.par)
	if s.s3m && (x.eff == slideUp || x.eff == slideDown) && x.par >= 0xE0 { // fine slides, once a row
		if t > 0 {
			return
		}
		p = float64(x.par&15) * unit
		if x.par >= 0xF0 {
			p *= 4
		}
	} else if x.eff == fineUp || x.eff == fineDown {
		if t > 0 {
			return
		}
	} else if t == 0 && x.eff != volumeSlide && x.eff != toneVolume && x.eff != vibratoVolume && x.eff != fineVolumeUp && x.eff != fineVolumeDown {
		return
	}
	switch x.eff {
	case slideUp, fineUp:
		c.period = max(c.period-p, 14)
	case slideDown, fineDown:
		c.period = min(c.period+p, 7000)
	case toneSlide, toneVolume:
		if t > 0 && c.target > 0 {
			if c.period < c.target {
				c.period = min(c.period+c.toneSpeed, c.target)
			} else {
				c.period = max(c.period-c.toneSpeed, c.target)
			}
		}
	}
	up, down := x.par>>4, x.par&15
	switch x.eff {
	case fineVolumeUp:
		if t == 0 {
			c.vol = min(c.vol+p/64, 1)
		}
	case fineVolumeDown:
		if t == 0 {
			c.vol = max(c.vol-p/64, 0)
		}
	case volumeSlide, toneVolume, vibratoVolume:
		switch {
		case s.s3m && down == 15 && up > 0:
			if t == 0 {
				c.vol = min(c.vol+float64(up)/64, 1)
			}
		case s.s3m && up == 15 && down > 0:
			if t == 0 {
				c.vol = max(c.vol-float64(down)/64, 0)
			}
		case t > 0 && up > 0:
			c.vol = min(c.vol+float64(up)/64, 1)
		case t > 0:
			c.vol = max(c.vol-float64(down)/64, 0)
		}
	}
}

// describe finds out how a sample sounds.
func (x *sample) describe() score.Instrument {
	in := score.Instrument{Name: x.name, Program: -1}
	if len(x.data) < 32 {
		return in
	}
	d := x.data
	if x.loopEnd == 0 {
		in.Seconds = float64(len(d)) / x.rate
	} else {
		loop := d[x.loopStart:x.loopEnd]
		d = append([]float64(nil), d[:x.loopEnd]...)
		for len(d) < 8192 { // short loops need more of the same to be measured
			d = append(d, loop...)
		}
	}
	// skip the attack, then use the loudest part
	win := min(4096, len(d))
	best, at := -1., 0
	for a := 0; a+win <= len(d); a += max(win/4, 1) {
		if x.loopEnd > 0 && len(x.data) > 8192 && a+win > x.loopEnd {
			break
		}
		if r := dsp.RMS(d[a : a+win]); r > best*1.05 {
			best, at = r, a
		}
	}
	part := d[at : at+win]
	rate := int(x.rate + .5)
	hz, ap := dsp.Pitch(part, rate, max(30, 2.5*x.rate/float64(win)), min(2000, x.rate/5))
	in.Noisy = ap > .5
	if ap < .25 && hz > 0 {
		in.Tune = 69 + 12*math.Log2(hz/440) - 60
		in.Tuned = true
	}
	m, n := dsp.Spectrum(part, 1024)
	num, den := 0., 0.
	for k := 1; k < len(m); k++ {
		num += m[k] * m[k] * float64(k) * x.rate / float64(n)
		den += m[k] * m[k]
	}
	if den > 0 {
		in.Bright = num / den
	}
	in.Drum = guessDrum(in, x.loopEnd > 0)
	return in
}

func guessDrum(in score.Instrument, loops bool) score.DrumKind {
	n := strings.ToLower(in.Name)
	has := func(w ...string) bool {
		for _, x := range w {
			if strings.Contains(n, x) {
				return true
			}
		}
		return false
	}
	switch {
	case has("bassd", "bass d", "bdrum", "kick", "bd "), n == "bd":
		return score.Kick
	case has("snare", "clap", "snr"):
		return score.Snare
	case has("hihat", "hi-hat", "hi hat", "hat", "shaker", "ride"):
		return score.Hat
	case has("crash", "cymb"):
		return score.Crash
	case has("tom ", "conga", "bongo", "timpani"), strings.HasPrefix(n, "tom"):
		return score.Tom
	case has("drum", "perc", "techhit"):
		if in.Bright > 3000 {
			return score.Hat
		}
		if in.Bright > 700 {
			return score.Snare
		}
		return score.Kick
	}
	if has("bas") {
		return score.NoDrum
	}
	if in.Noisy && !loops && in.Seconds < 1.2 { // nothing in the name, but it sounds like one
		switch {
		case in.Bright > 1900:
			return score.Hat
		case in.Bright > 350:
			return score.Snare
		default:
			return score.Kick
		}
	}
	return score.NoDrum
}
