// Package notes finds melody, bass, chords and beat in a recording and writes them down as a score.
// It uses a small neural network, Basic Pitch, that runs in plain Go. The result is a draft to be
// checked by ear, not a finished arrangement.
package notes

import (
	"errors"
	"math"
	"sync"

	"github.com/hjkoskel/c64soundtools/dsp"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/score"
)

// FrameRate is how many frames per second Heard has.
const FrameRate = float64(netRate) / netHop

// LowestKey is the MIDI note of the first key in a frame.
const LowestKey = 21

// Frame has a value from 0 to 1 for every key of a piano.
type Frame [keys]float32

// Heard is what the network heard: for every frame and key, how likely the key sounds and how
// likely it was struck just then.
type Heard struct {
	On, Struck []Frame
}

// Listen runs the network over a recording. progress, if not nil, is called with 0 to 1.
func Listen(s pcm.Sound, progress func(float64)) (*Heard, error) {
	net, err := loadNet()
	if err != nil {
		return nil, err
	}
	src := s.Resample(netRate).Samples
	if len(src) < netRate/4 {
		return nil, errors.New("notes: the recording is too short")
	}
	// windows overlap by 30 frames; the 15 at each end are not used
	const edge = 15
	const hop = netWindow - 2*edge*netHop
	x := make([]float32, len(src))
	for i, v := range src {
		x[i] = float32(v)
	}
	windows := (len(x) + hop - 1) / hop
	outs := make([][]*tensor, windows)
	var mu sync.Mutex
	done := 0
	dsp.Parallel(windows, 1, func(a, b int) {
		for i := a; i < b; i++ {
			w := make([]float32, netWindow)
			if from := i*hop - edge*netHop; from < 0 {
				copy(w[-from:], x)
			} else {
				copy(w, x[from:])
			}
			out, e := net.run(w)
			mu.Lock()
			if e != nil {
				err = e
			}
			outs[i] = out
			done++
			if progress != nil {
				progress(float64(done) / float64(windows))
			}
			mu.Unlock()
			if e != nil {
				return
			}
		}
	})
	if err != nil {
		return nil, err
	}
	n := len(x) / netHop
	h := &Heard{On: make([]Frame, n), Struck: make([]Frame, n)}
	for f := range n {
		w := min(f*netHop/hop, windows-1)
		k := edge + int(math.Round(float64(f*netHop-w*hop)/netHop))
		k = min(k, netFrames-1)
		copy(h.On[f][:], outs[w][1].data[k*keys:(k+1)*keys])
		copy(h.Struck[f][:], outs[w][2].data[k*keys:(k+1)*keys])
	}
	return h, nil
}

// Seconds is the length of what was heard.
func (h *Heard) Seconds() float64 { return float64(len(h.On)) / FrameRate }

// Options are the settings of Score. The zero value is fine.
type Options struct {
	Threshold float64 // how sure the network must be of a note, 0 to 1; 0 means 0.3
	BPM       float64 // tempo if it is known; 0 finds it
	Free      bool    // keep the timing as it was played; this also happens when no beat is found
	NoChords  bool
	Low, High int // range of the melody in MIDI notes; 0 means 53 to 96
}

// Report tells how the recording was understood.
type Report struct {
	BPM    float64
	Steady float64 // how well the note starts lie on the beat grid: 1 exactly, 0 not at all
	Free   bool    // the timing was kept as played, because no beat fits (or Options.Free)
	Parts  int     // steps per beat that notes are moved to: 4 for sixteenths, 3 for triplets
	Melody int     // numbers of notes
	Bass   int
	Chords int
}

type note struct {
	from, to int // frames
	key      int // MIDI note
	vel      float64
}

const beatTicks = 24

// Tracks are the names of the tracks that Score makes.
var Tracks = [3]string{"melody", "bass", "chords"}

// Score writes down melody, bass and chords on three tracks.
func (h *Heard) Score(o Options) (*score.Score, Report, error) {
	if o.Threshold == 0 {
		o.Threshold = .3
	}
	if o.Low == 0 {
		o.Low = 53
	}
	if o.High == 0 {
		o.High = 96
	}
	var rep Report
	mel := h.segment(h.melody(o.Low, o.High, o.Threshold*.7))
	bass := h.segment(h.bass(o.Threshold))
	bass = without(bass, mel)
	if len(mel)+len(bass) == 0 {
		return nil, rep, errors.New("notes: no notes heard")
	}
	beats := h.beats(o.BPM)
	period := (beats[len(beats)-1] - beats[0]) / float64(len(beats)-1)
	rep.BPM = 60 * FrameRate / period
	pos := func(f int) float64 { // frame to beats
		x := float64(f)
		i := 1
		for i < len(beats)-1 && beats[i] < x {
			i++
		}
		return float64(i-1) + (x-beats[i-1])/(beats[i]-beats[i-1])
	}
	// Steps per beat: how sharply the note starts gather around the lines of a grid, wherever those
	// lines are, shows which grid is right and how far it is from the beats.
	parts, shift := 4, 0.
	for _, q := range []int{4, 3, 6, 8} {
		re, im, all := 0., 0., 0.
		for _, l := range [][]note{mel, bass} {
			for _, n := range l {
				sin, cos := math.Sincos(2 * math.Pi * pos(n.from) * float64(q))
				re, im, all = re+n.vel*cos, im+n.vel*sin, all+n.vel
			}
		}
		fit := math.Hypot(re, im) / all
		if margin := map[int]float64{4: -1, 3: .1, 6: .1, 8: .15}[q]; fit > rep.Steady+margin {
			rep.Steady, parts = fit, q
			shift = math.Atan2(im, re) / (2 * math.Pi * float64(q))
		}
	}
	rep.Free = o.Free || o.BPM == 0 && rep.Steady < .15
	onBeat := pos
	pos = func(f int) float64 { return onBeat(f) - shift }
	rep.Parts = parts

	sc := &score.Score{Loop: -1, Beat: beatTicks, Tempo: []score.Tempo{{Tick: 0, Hz: rep.BPM / 60 * beatTicks}}}
	first := math.Inf(1) // the music starts at tick 0, on a beat
	for _, l := range [][]note{mel, bass} {
		if len(l) > 0 {
			first = min(first, math.Floor(pos(l[0].from)+.1))
		}
	}
	// the tempo may change every eight beats, if it does so clearly
	const phrase = 8
	hz := 0.
	sc.Tempo = nil
	for i := max(int(first), 0); i+1 < len(beats); i += phrase {
		j := min(i+phrase, len(beats)-1)
		v := FrameRate * float64(j-i) / (beats[j] - beats[i]) * beatTicks
		if math.Abs(v/hz-1) > .03 && (j-i == phrase || hz == 0) {
			hz = v
			sc.Tempo = append(sc.Tempo, score.Tempo{Tick: (i - max(int(first), 0)) * beatTicks, Hz: v})
		}
	}
	if len(sc.Tempo) == 1 {
		sc.Tempo[0].Hz = rep.BPM / 60 * beatTicks
	}
	tick := func(f int) int {
		return int(math.Round((pos(f)-first)*float64(parts))) * beatTicks / parts
	}
	if rep.Free {
		sc.Beat, sc.Tempo = 25, []score.Tempo{{Tick: 0, Hz: 50}}
		start := 1 << 30
		for _, l := range [][]note{mel, bass} {
			if len(l) > 0 {
				start = min(start, l[0].from)
			}
		}
		tick = func(f int) int { return int(math.Round(float64(f-start) / FrameRate * 50)) }
	}
	add := func(name string, l []note) int {
		id := len(sc.Tracks)
		sc.Tracks = append(sc.Tracks, score.Track{Name: name})
		sc.Instruments = append(sc.Instruments, score.Instrument{Name: name, Program: -1})
		count, last := 0, -1
		for _, n := range l {
			a, b := max(tick(n.from), 0), tick(n.to)
			if last >= 0 && a <= sc.Notes[last].Start && id < 2 { // both moved to the same place: the longer stays
				p := &sc.Notes[last]
				if b-a > p.End-p.Start {
					p.Pitch, p.End = float64(n.key), max(b, a+1)
				}
				continue
			}
			if b <= a {
				b = a + beatTicks/parts/2
			}
			if last >= 0 && id < 2 {
				sc.Notes[last].End = min(sc.Notes[last].End, a)
			}
			last = len(sc.Notes)
			sc.Notes = append(sc.Notes, score.Note{Track: id, Ins: id, Start: a, End: b, Pitch: float64(n.key), Vel: n.vel})
			sc.End = max(sc.End, b)
			count++
		}
		return count
	}
	rep.Melody = add(Tracks[0], mel)
	rep.Bass = add(Tracks[1], bass)
	if !o.NoChords {
		rep.Chords = add(Tracks[2], h.chords(beats, o.Threshold))
	}
	if !rep.Free { // whole bars of beats
		sc.End = (sc.End + beatTicks - 1) / beatTicks * beatTicks
	}
	sc.Sort()
	return sc, rep, nil
}

// melody and bass give a key for every frame, 0 where there is none.
func (h *Heard) melody(lo, hi int, threshold float64) []int {
	return h.path(lo, hi, 1.5, .3, threshold)
}

func (h *Heard) bass(threshold float64) []int { return h.path(26, 55, -3, .15, threshold) }

// path finds the line through the frames that is likely as a whole: keys the network is sure of,
// few and small jumps. height prefers high keys, or low ones if it is negative.
func (h *Heard) path(lo, hi int, height, jump, threshold float64) []int {
	n := hi - lo + 1
	if len(h.On) == 0 {
		return nil
	}
	move := make([]float64, n)
	for d := 1; d < n; d++ {
		move[d] = -jump * (min(float64(d), 12) + 4)
	}
	cost := make([]float64, n)
	from := make([][]uint8, len(h.On))
	for f := range h.On {
		next := make([]float64, n)
		from[f] = make([]uint8, n)
		for k := range n {
			best, at := cost[k], k
			if f > 0 {
				for j, c := range cost {
					if c += move[abs(j-k)]; c > best {
						best, at = c, j
					}
				}
			}
			p := float64(h.On[f][lo+k-LowestKey])
			next[k] = best + math.Log(p+.02) + height*float64(lo+k-LowestKey)/keys
			from[f][k] = uint8(at)
		}
		cost = next
	}
	k := 0
	for i, c := range cost {
		if c > cost[k] {
			k = i
		}
	}
	out := make([]int, len(h.On))
	for f := len(out) - 1; f >= 0; f-- {
		if float64(h.On[f][lo+k-LowestKey]) >= threshold {
			out[f] = lo + k
		}
		k = int(from[f][k])
	}
	return out
}

func abs(x int) int { return max(x, -x) }

// segment turns keys per frame into notes. A key struck again starts a new note.
func (h *Heard) segment(line []int) []note {
	const short = 5 // frames, 58 ms
	var out []note
	for f := 0; f < len(line); {
		k, a := line[f], f
		if k == 0 {
			f++
			continue
		}
		sum := 0.
		for ; f < len(line); f++ {
			if line[f] != k {
				// a gap of a frame or two is not a new note
				g := f
				for g < len(line) && g-f < 3 && line[g] == 0 {
					g++
				}
				if g == f || g >= len(line) || line[g] != k {
					break
				}
			}
			if s := h.Struck[f][k-LowestKey]; f-a > short && s > .5 && s >= h.Struck[f-1][k-LowestKey] && (f+1 >= len(line) || s > h.Struck[f+1][k-LowestKey]) {
				break
			}
			sum += float64(h.On[f][k-LowestKey])
		}
		if f-a >= short {
			out = append(out, note{a, f, k, min(sum/float64(f-a), 1)})
		}
		if f == a {
			f++
		}
	}
	return out
}

// without leaves out bass notes that are really the melody.
func without(bass, mel []note) []note {
	var out []note
	i := 0
	for _, n := range bass {
		for i < len(mel) && mel[i].to <= n.from {
			i++
		}
		same := 0
		for j := i; j < len(mel) && mel[j].from < n.to; j++ {
			if mel[j].key == n.key {
				same += min(n.to, mel[j].to) - max(n.from, mel[j].from)
			}
		}
		if same*2 < n.to-n.from {
			out = append(out, n)
		}
	}
	return out
}

// chords gives up to three notes for every beat, from the average over the beat.
func (h *Heard) chords(beats []float64, threshold float64) []note {
	var out []note
	open := [12]int{}
	for i := range open {
		open[i] = -1
	}
	for i := 0; i+1 < len(beats); i++ {
		a, b := max(int(beats[i]+.5), 0), min(int(beats[i+1]+.5), len(h.On))
		if b <= a {
			continue
		}
		var class [12]float64
		for k := range keys {
			s := 0.
			for f := a; f < b; f++ {
				s += float64(h.On[f][k])
			}
			c := (k + LowestKey) % 12
			class[c] = max(class[c], s/float64(b-a))
		}
		var on [12]bool
		for range 3 {
			best := -1
			for c, v := range class {
				if !on[c] && v > threshold && (best < 0 || v > class[best]) {
					best = c
				}
			}
			if best >= 0 {
				on[best] = true
			}
		}
		for c := range on {
			switch {
			case !on[c]:
				open[c] = -1
			case open[c] >= 0:
				out[open[c]].to = b
			default:
				open[c] = len(out)
				out = append(out, note{a, b, 48 + c, min(class[c], 1)})
			}
		}
	}
	return out
}
