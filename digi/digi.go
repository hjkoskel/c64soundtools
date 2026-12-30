// Package digi turns recordings into 4-bit samples for the SID's volume register, stored in one of
// three ways: plain, with a codebook, or as steps.
package digi

import (
	"errors"
	"fmt"
	"math"

	"github.com/hjkoskel/c64soundtools/dsp"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/sid"
)

// Codec is a way to store samples.
type Codec int

const (
	Auto  Codec = iota - 1
	PCM4        // 4 bits per sample
	VQ          // one byte for 2 to 16 samples, from a codebook that all clips share
	Step2       // 2 bits per sample and one byte per 32 samples
)

func (c Codec) String() string {
	switch c {
	case PCM4:
		return "pcm4"
	case VQ:
		return "vq"
	case Step2:
		return "step2"
	}
	return "auto"
}

// ParseCodec finds a codec by name.
func ParseCodec(s string) (Codec, error) {
	for c := Auto; c <= Step2; c++ {
		if c.String() == s || s == "" {
			return c, nil
		}
	}
	return Auto, fmt.Errorf("digi: unknown codec %q; there are auto, pcm4, vq and step2", s)
}

// Rates that make sense: below, speech is hard to follow; above, the C64 cannot keep up.
const (
	MinRate      = 3000
	MaxRate      = 8000
	MaxRateStep2 = 6000 // it takes the most work to play
	// MaxClips is how many clips a bank holds.
	MaxClips = 62
	pages    = 256
)

// Options are the settings of a bank. The zero value is a good start, with Codec: Auto.
type Options struct {
	Codec    Codec
	Rate     int     // samples per second; 0 chooses
	Length   int     // samples per byte of the codebook, 3 to 16; 0 chooses
	Budget   int     // bytes that all clips together may take; 0 for no limit
	Treble   float64 // boost above 1500 Hz in dB; 0 means 5, a negative value none
	Flat     bool    // no compressor: keep the loud and quiet parts as they are
	KeepEnds bool    // keep silence at both ends
}

// Clip is a recording with its name.
type Clip struct {
	Name  string
	Sound pcm.Sound
}

// Stored is an encoded clip.
type Stored struct {
	Name    string
	Data    []byte
	Samples int
}

// Bank is a set of clips that share codec, rate and codebook.
type Bank struct {
	Codec    Codec
	Rate     int
	Length   int    // samples per byte (VQ)
	Codebook []byte // Length tables of 256 levels
	Clips    []Stored
}

// Report tells how good the result is.
type Report struct {
	Bytes   int
	Seconds float64
	SNR     float64   // dB, against the prepared sound at the same rate
	Clarity []float64 // of every clip: 0 to 1, how well speech can be understood (after STOI); NaN if too short
}

// Mean is the average clarity of the clips that are long enough to judge.
func (r Report) Mean() float64 {
	s, n := 0., 0
	for _, c := range r.Clarity {
		if !math.IsNaN(c) {
			s, n = s+c, n+1
		}
	}
	return s / float64(n)
}

// Prepare brings a sound into the form that survives 4 bits best: no rumble, more treble, even
// loudness. The result is in volume steps, 0 to 15.
func Prepare(s pcm.Sound, rate int, o Options) []float64 {
	x := s.Resample(rate).Samples
	dsp.HighPass(120, rate).Apply(x)
	if o.Treble >= 0 {
		db := o.Treble
		if db == 0 {
			db = 5
		}
		dsp.HighShelf(1500, db, rate).Apply(x)
	}
	if !o.Flat {
		if p := dsp.Percentile(x, .999); p > 0 { // the compressor should not care how loud the file is
			for i := range x {
				x[i] *= .35 / p
			}
		}
		dsp.Compress(x, rate, .08, 4, .00125, .02)
	}
	p := dsp.Percentile(x, .995)
	if p == 0 {
		p = 1
	}
	for i, v := range x {
		x[i] = min(max(7.5+v*7.5/p, 0), 15)
	}
	return x
}

// stored is the size of n samples.
func stored(c Codec, length, n int) int {
	switch c {
	case VQ:
		return (n + length - 1) / length
	case Step2:
		full, rest := n/32*9, n%32
		if rest > 0 {
			full += 1 + (rest+3)/4
		}
		return full
	}
	return (n + 1) / 2
}

type plan struct {
	codec        Codec
	rate, length int
}

func (p plan) size(clips []pcm.Sound) int {
	n := 8 + 4*len(clips)
	if p.codec == VQ {
		n += pages * p.length
	}
	for _, c := range clips {
		n += stored(p.codec, p.length, int(math.Round(float64(len(c.Samples))*float64(p.rate)/float64(c.Rate))))
	}
	return n
}

// fit lowers the rate until the clips fit in the budget; it gives false if even MinRate is too much.
func (p plan) fit(clips []pcm.Sound, budget int) (plan, bool) {
	if budget <= 0 || p.size(clips) <= budget {
		return p, true
	}
	lo, hi := MinRate-1, p.rate
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		q := p
		if q.rate = mid; q.size(clips) <= budget {
			lo = mid
		} else {
			hi = mid
		}
	}
	p.rate = lo
	return p, lo >= MinRate
}

// Encode stores clips in one bank. progress, if not nil, is called with 0 to 1.
func Encode(clips []Clip, o Options, progress func(float64)) (*Bank, Report, error) {
	var rep Report
	if len(clips) == 0 || len(clips) > MaxClips {
		return nil, rep, fmt.Errorf("digi: a bank holds 1 to %d clips, not %d", MaxClips, len(clips))
	}
	if o.Rate != 0 && (o.Rate < 1000 || o.Rate > MaxRate) {
		return nil, rep, errors.New("digi: the rate must be 1000 to 8000 samples per second, and at most 6000 for step2")
	}
	if o.Length != 0 && (o.Length < 3 || o.Length > 16) {
		return nil, rep, errors.New("digi: vq takes 3 to 16 samples per byte; with 2 it would be the same as pcm4")
	}
	if progress == nil {
		progress = func(float64) {}
	}
	cut := make([]pcm.Sound, len(clips))
	source, seconds := 0, 0.
	for i, c := range clips {
		if len(c.Sound.Samples) == 0 || c.Sound.Rate <= 0 {
			return nil, rep, fmt.Errorf("digi: clip %q is empty", c.Name)
		}
		cut[i] = c.Sound
		if !o.KeepEnds {
			cut[i] = c.Sound.Trim(.045)
		}
		if len(cut[i].Samples) == 0 {
			return nil, rep, fmt.Errorf("digi: clip %q is silent", c.Name)
		}
		source = max(source, c.Sound.Rate)
		seconds += cut[i].Seconds()
	}

	// the plans to compare
	top := min(MaxRate, source)
	if o.Rate > 0 {
		top = o.Rate
	}
	var plans []plan
	add := func(c Codec, length int) {
		if o.Codec != Auto && o.Codec != c {
			return
		}
		p := plan{c, top, length}
		if c == Step2 {
			p.rate = min(top, MaxRateStep2)
		}
		if p, ok := p.fit(cut, o.Budget); ok && (o.Rate == 0 || p.rate == o.Rate) {
			plans = append(plans, p)
		}
	}
	add(PCM4, 0)
	add(Step2, 0)
	for l := 3; l <= 8; l++ {
		if o.Length == 0 || o.Length == l {
			add(VQ, l)
		}
	}
	if o.Length > 8 {
		add(VQ, o.Length)
	}
	if len(plans) == 0 && o.Budget <= 0 {
		return nil, rep, fmt.Errorf("digi: step2 plays at most %d samples per second", MaxRateStep2)
	}
	if len(plans) == 0 {
		return nil, rep, fmt.Errorf("digi: %.1f seconds do not fit in %d bytes", seconds, o.Budget)
	}
	best := plans[0]
	if o.Budget <= 0 { // nothing to weigh against: good quality at about 2 KB per second
		for _, p := range plans {
			if p.codec == VQ && (p.length == 4 || o.Length != 0) && (seconds > 2 || o.Codec == VQ) || p.codec == Step2 && seconds <= 2 {
				best = p
			}
		}
	} else if len(plans) > 1 {
		score := -1.
		for i, p := range plans {
			_, r := encode(clips, cut, p, o, 12)
			if m := r.Mean(); m > score || math.IsNaN(m) && score <= 0 && p.rate > best.rate {
				best = p
				if !math.IsNaN(m) {
					score = m
				}
			}
			progress(float64(i+1) / float64(len(plans)+1))
		}
	}
	b, rep := encode(clips, cut, best, o, 60)
	progress(1)
	return b, rep, nil
}

func encode(clips []Clip, cut []pcm.Sound, p plan, o Options, rounds int) (*Bank, Report) {
	x := make([][]float64, len(cut))
	dsp.Parallel(len(cut), 1, func(a, z int) {
		for i := a; i < z; i++ {
			x[i] = Prepare(cut[i], p.rate, o)
		}
	})
	b := &Bank{Codec: p.codec, Rate: p.rate, Length: p.length}
	data := make([][]byte, len(x))
	switch p.codec {
	case VQ:
		b.Codebook, data = vqEncode(x, p.length, rounds)
	default:
		dsp.Parallel(len(x), 1, func(a, z int) {
			for i := a; i < z; i++ {
				if p.codec == Step2 {
					data[i] = stepEncode(x[i])
				} else {
					data[i] = pcmEncode(x[i])
				}
			}
		})
	}
	for i := range x {
		b.Clips = append(b.Clips, Stored{Name: clips[i].Name, Data: data[i], Samples: len(x[i])})
	}
	rep := Report{Bytes: len(b.Bytes()), Clarity: make([]float64, len(x))}
	var sig, err float64
	for i := range x {
		rep.Seconds += float64(len(x[i])) / float64(p.rate)
		m := 0.
		for _, v := range x[i] {
			m += v
		}
		m /= float64(len(x[i]))
		for k, l := range b.Levels(i) {
			sig += (x[i][k] - m) * (x[i][k] - m)
			err += (x[i][k] - float64(l)) * (x[i][k] - float64(l))
		}
	}
	rep.SNR = 10 * math.Log10(sig/max(err, 1e-9))
	dsp.Parallel(len(x), 1, func(a, z int) {
		for i := a; i < z; i++ {
			const r = 12000
			rep.Clarity[i] = Clarity(pcm.Sound{Rate: r, Samples: Prepare(cut[i], r, o)}, b.Preview(i, r))
		}
	})
	return b, rep
}

func pcmEncode(x []float64) []byte {
	out := make([]byte, (len(x)+1)/2)
	for i := range 2 * len(out) {
		q := byte(8)
		if i < len(x) {
			q = byte(min(max(math.Round(x[i]), 0), 15))
		}
		if i&1 == 0 {
			q <<= 4
		}
		out[i/2] |= q
	}
	return out
}

// Levels gives the volume levels that the C64 plays for a clip.
func (b *Bank) Levels(clip int) []byte {
	c := b.Clips[clip]
	out := make([]byte, 0, c.Samples+16)
	switch b.Codec {
	case VQ:
		for _, w := range c.Data {
			for k := range b.Length {
				out = append(out, b.Codebook[k*pages+int(w)])
			}
		}
	case Step2:
		s := byte(8)
		for at := 0; at < len(c.Data); at += 9 {
			d := c.Data[at:min(at+9, len(c.Data))]
			a, z := d[0]>>4, d[0]&15
			step := [4]byte{a, -a, z, -z}
			for _, v := range d[1:] {
				for range 4 {
					s += step[v&3]
					out = append(out, s&15)
					v >>= 2
				}
			}
		}
	default:
		for _, v := range c.Data {
			out = append(out, v>>4, v&15)
		}
	}
	if c.Samples > 0 && c.Samples < len(out) {
		out = out[:c.Samples]
	}
	return out
}

// Preview is what a clip sounds like on the C64, steps included.
func (b *Bank) Preview(clip, rate int) pcm.Sound {
	l := b.Levels(clip)
	const over = 8
	up := make([]float64, len(l)*rate*over/b.Rate)
	for i := range up {
		up[i] = (float64(l[min(i*b.Rate/(rate*over), len(l)-1)]) - 7.5) / 7.5
	}
	return pcm.Sound{Rate: rate, Samples: dsp.Resample(up, rate*over, rate, .45)}
}

// Bytes is the bank as the player in digi.s reads it.
func (b *Bank) Bytes() []byte {
	per := b.Length
	if b.Codec != VQ {
		per = 2
	}
	out := make([]byte, 8+4*len(b.Clips))
	put := func(at, v int) { out[at], out[at+1] = byte(v), byte(v>>8) }
	out[0], out[1] = byte(b.Codec), byte(per)
	for i, s := range []sid.System{sid.PAL, sid.NTSC} {
		put(4+2*i, int(math.Round(s.Clock()/float64(b.Rate)))-1)
	}
	if b.Codec == VQ {
		put(2, len(out))
		out = append(out, b.Codebook...)
	}
	for i, c := range b.Clips {
		put(8+4*i, len(out))
		put(10+4*i, len(c.Data))
		out = append(out, c.Data...)
	}
	return out
}
