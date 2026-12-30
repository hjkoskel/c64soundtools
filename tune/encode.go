package tune

import (
	"errors"
	"fmt"
	"sort"

	"github.com/hjkoskel/c64soundtools/sid"
)

// Stats tells how the bytes of a bank are spent.
type Stats struct {
	Bytes, Tables, Streams, Parts int
	PartCount                     int
	Plain                         int // size without shared parts
}

// item is an event or, if call is not 0, a call of part call-1 moved by shift semitones.
type item struct {
	Event
	call, shift int
}

// seq is a piece of a voice that is played from its start: the player's state is not known there.
type seq struct {
	items []item
	arps  bool // the voice uses arpeggios
}

// Encode stores the bank as bytes for the player. Repeated passages are stored once, also when they
// are repeated at another pitch or in another voice.
func (b *Bank) Encode() ([]byte, Stats, error) {
	if err := b.Validate(); err != nil {
		return nil, Stats{}, err
	}
	type voice struct{ intro, body int } // indexes of sequences, -1 if none
	var seqs []seq
	voices := make([][3]voice, len(b.Tunes))
	add := func(ev []Event, arps bool) int {
		if len(ev) == 0 {
			return -1
		}
		s := seq{arps: arps}
		for _, e := range ev {
			s.items = append(s.items, item{Event: normal(e)})
		}
		seqs = append(seqs, s)
		return len(seqs) - 1
	}
	for ti := range b.Tunes {
		t := &b.Tunes[ti]
		first := true
		for vi, v := range t.ready() {
			voices[ti][vi] = voice{-1, -1}
			if len(v) == 0 {
				continue
			}
			arps := false
			for _, e := range v {
				arps = arps || e.Arp > 0
			}
			if t.Loop < 0 {
				voices[ti][vi].intro = add(v, arps)
				first = false
				continue
			}
			intro, body := Split(v, t.Loop)
			if first { // the tempo at the loop point must hold again after going back
				hz, changes := t.Hz, false
				for _, e := range intro {
					if e.Hz > 0 {
						hz, changes = e.Hz, true
					}
				}
				for _, e := range body {
					changes = changes || e.Hz > 0
				}
				if changes && body[0].Hz == 0 {
					body[0].Hz = hz
				}
			}
			first = false
			voices[ti][vi] = voice{add(intro, arps), add(body, arps)}
		}
	}
	st := Stats{Plain: total(seqs, nil)}
	packed, parts := seqs, [][]item(nil)
	if !b.NoParts {
		packed, parts = pack(seqs)
	}
	if err := unpackCheck(seqs, packed, parts); err != nil {
		return nil, st, err
	}

	// tables
	out := make([]byte, headerSize+tuneSize*len(b.Tunes))
	put := func(at, v int) { out[at], out[at+1] = byte(v), byte(v>>8) }
	put(0, len(out))
	for _, i := range b.Instruments {
		out = append(out, i.bytes()...)
	}
	put(2, len(out)-4) // arpeggio numbers start from 1
	for _, a := range b.Arps {
		for i := range 4 {
			o := byte(0x80)
			if i < len(a) {
				o = byte(int8(a[i]))
			}
			out = append(out, o)
		}
	}
	put(4, len(out)-1) // drum numbers start from 1
	base := len(out)
	out = append(out, make([]byte, len(b.Drums))...)
	for i, d := range b.Drums {
		at := len(out) - base + 1
		if at+3+2*len(d.Frames) > 256 {
			return nil, st, errors.New("tune: the drums take more than 256 bytes")
		}
		out[base+i] = byte(at)
		out = append(out, d.AD, d.SR)
		for _, f := range d.Frames {
			out = append(out, f.Wave, f.Freq)
		}
		out = append(out, 0)
	}
	out[6] = byte(len(b.Tunes))
	st.Tables = len(out)

	// parts, then streams; calls of parts are known by then
	partArps := partArps(packed, len(parts))
	at := make([]int, len(parts))
	for i, p := range parts {
		at[i] = len(out)
		out = append(out, encode(seq{p, partArps[i]}, nil)...)
		out = append(out, cRet)
	}
	st.Parts, st.PartCount = len(out)-st.Tables, len(parts)
	for ti, t := range b.Tunes {
		h := headerSize + tuneSize*ti
		for vi := range t.Voices {
			v := voices[ti][vi]
			if v.intro < 0 && v.body < 0 {
				continue
			}
			put(h+2*vi, len(out))
			if v.intro >= 0 {
				out = append(out, encode(packed[v.intro], at)...)
			}
			if v.body < 0 {
				out = append(out, cEnd)
				continue
			}
			loop := len(out)
			out = append(out, encode(packed[v.body], at)...)
			out = append(out, cJump, byte(loop), byte(loop>>8))
		}
		for i, s := range []sid.System{sid.PAL, sid.NTSC} {
			put(h+6+2*i, int(step(t.Hz, s)))
		}
	}
	st.Bytes = len(out)
	st.Streams = st.Bytes - st.Tables - st.Parts
	if len(out) > 0xFFFF {
		return nil, st, errors.New("tune: the bank is larger than 64 KB")
	}
	if err := b.verify(out); err != nil {
		return nil, st, err
	}
	return out, st, nil
}

// partArps tells which parts are used by a voice with arpeggios.
func partArps(seqs []seq, n int) []bool {
	r := make([]bool, n)
	for _, s := range seqs {
		for _, it := range s.items {
			if it.call > 0 && s.arps {
				r[it.call-1] = true
			}
		}
	}
	return r
}

// coder turns items into bytes, or only counts them.
type coder struct {
	out           []byte
	n             int
	count         bool
	dur, ins, arp int // what the player has set, -1 if not known
}

func (c *coder) b(b ...byte) {
	if c.count {
		c.n += len(b)
		return
	}
	c.out = append(c.out, b...)
}

func (c *coder) item(it *item, arps bool, at []int) {
	if it.call > 0 {
		o := 0
		if at != nil {
			o = at[it.call-1]
		}
		if it.shift == 0 {
			c.b(cCall, byte(o), byte(o>>8))
		} else {
			c.b(cCallT, byte(o), byte(o>>8), byte(int8(it.shift)))
		}
		c.dur, c.ins = -1, -1
		if arps {
			c.arp = -1
		}
		return
	}
	if it.Hz > 0 {
		p, n := step(it.Hz, sid.PAL), step(it.Hz, sid.NTSC)
		c.b(cTempo, byte(p), byte(p>>8), byte(n), byte(n>>8))
	}
	if it.Drum > 0 {
		c.b(cDrum, byte(it.Drum))
	}
	code := byte(cOff)
	switch it.Kind {
	case Keep:
		code = cKeep
	case Note:
		if it.Ins != c.ins && !it.Tie {
			c.b(cIns | byte(it.Ins))
			c.ins = it.Ins
		}
		if it.Arp != c.arp {
			c.b(cArp | byte(it.Arp))
			c.arp = it.Arp
		}
		if it.Tie {
			c.b(cTie)
		}
		code = byte(it.Note)
	}
	for n := it.Ticks; n > 0; {
		d := min(n, 64)
		if d != c.dur {
			c.b(cDur | byte(d-1))
			c.dur = d
		}
		c.b(code)
		code = cKeep
		n -= d
	}
}

func start(arps bool) coder {
	c := coder{dur: -1, ins: -1, arp: -1}
	if !arps {
		c.arp = 0
	}
	return c
}

func encode(s seq, at []int) []byte {
	c := start(s.arps)
	for i := range s.items {
		c.item(&s.items[i], s.arps, at)
	}
	return c.out
}

func cost(items []item, arps bool) int {
	c := start(arps)
	c.count = true
	for i := range items {
		c.item(&items[i], arps, nil)
	}
	return c.n
}

func total(seqs []seq, parts [][]item) int {
	n := 0
	for _, s := range seqs {
		n += cost(s.items, s.arps)
	}
	pa := partArps(seqs, len(parts))
	for i, p := range parts {
		n += cost(p, pa[i]) + 1
	}
	return n
}

// same tells whether item a can be part item b, and gives the difference in pitch.
func same(a, b *item) (shift int, ok bool) {
	if a.call > 0 {
		return 0, false
	}
	x, y := a.Event, b.Event
	shift = x.Note - y.Note
	x.Note, y.Note = 0, 0
	return shift, x == y
}

type repeat struct{ gain, seq, at, n int }

// pack finds repeated passages and moves them into parts: always the one that saves most, until
// nothing gets shorter.
func pack(seqs []seq) ([]seq, [][]item) {
	cur := append([]seq(nil), seqs...)
	var parts [][]item
	size := total(cur, parts)
	for len(parts) < 1000 {
		n := 0
		for _, s := range cur {
			n += len(s.items)
		}
		found := append(repeats(cur, n, false), repeats(cur, n, true)...)
		sort.Slice(found, func(i, j int) bool {
			a, b := found[i], found[j]
			switch {
			case a.gain != b.gain:
				return a.gain > b.gain
			case a.n != b.n:
				return a.n > b.n
			case a.seq != b.seq:
				return a.seq < b.seq
			}
			return a.at < b.at
		})
		found = found[:min(len(found), 100)]
		defs := make([][]item, len(found))
		for i, r := range found {
			defs[i] = append([]item(nil), cur[r.seq].items[r.at:r.at+r.n]...)
		}
		// Searching is slow and trying is fast, so one search serves for several parts, as long as
		// they save about as much as the first.
		first := 0
		for len(parts) < 1000 {
			best := size
			var bs []seq
			var bp []item
			for i, r := range found {
				if size-best > r.gain+20 { // the rest cannot be better
					break
				}
				next := replace(cur, defs[i], len(parts)+1)
				if t := total(next, append(parts[:len(parts):len(parts)], defs[i])); t < best {
					best, bs, bp = t, next, defs[i]
				}
			}
			if bs == nil || first > 0 && (size-best)*4 < first*3 {
				break
			}
			if first == 0 {
				first = size - best
			}
			cur, size = bs, best
			parts = append(parts, bp)
		}
		if first == 0 {
			break
		}
	}
	return cur, parts
}

// repeats lists passages that occur more than once, with an estimate of what a part would save.
func repeats(seqs []seq, n int, moved bool) []repeat {
	type key struct {
		h uint64
		n int
	}
	type seen struct{ times, end, seq, at int }
	longest := min(300, max(12, 3_000_000/max(n, 1)))
	m := make(map[key]seen, n*8)
	pos := 0
	for si, s := range seqs {
		for at := range s.items {
			h := uint64(14695981039346656037)
			base, have := 0, !moved
			for l := 1; l <= longest && at+l <= len(s.items); l++ {
				it := &s.items[at+l-1]
				if it.call > 0 {
					break
				}
				note := 0
				if it.Kind == Note {
					if !have {
						base, have = it.Note, true
					}
					note = it.Note - base + 200
				}
				tie := 0
				if it.Tie {
					tie = 1
				}
				for _, x := range [...]int{int(it.Kind) | tie<<2 | it.Ins<<3 | it.Arp<<8 | it.Drum<<13, note, it.Ticks, int(it.Hz * 1000)} {
					h = (h ^ uint64(x)) * 1099511628211
					h ^= h >> 31
				}
				if l == 1 {
					continue
				}
				k := key{h, l}
				o, ok := m[k]
				switch {
				case !ok:
					m[k] = seen{1, pos + at + l, si, at}
				case pos+at >= o.end:
					o.times++
					o.end = pos + at + l
					m[k] = o
				}
			}
		}
		pos += len(s.items)
	}
	var out []repeat
	call := 3
	if moved {
		call = 4
	}
	for k, o := range m {
		if o.times < 2 {
			continue
		}
		c := cost(seqs[o.seq].items[o.at:o.at+k.n], false)
		if g := o.times*(c-call) - c - 1; g > -4 {
			out = append(out, repeat{g, o.seq, o.at, k.n})
		}
	}
	return out
}

// replace puts calls of the new part id in the place of every passage equal to def.
func replace(seqs []seq, def []item, id int) []seq {
	out := make([]seq, len(seqs))
	for si, s := range seqs {
		n := seq{arps: s.arps}
		for i := 0; i < len(s.items); {
			ok, shift, have := i+len(def) <= len(s.items), 0, false
			for j := 0; ok && j < len(def); j++ {
				d, eq := same(&s.items[i+j], &def[j])
				if !eq {
					ok = false
				} else if def[j].Kind == Note {
					if have && d != shift {
						ok = false
					}
					shift, have = d, true
				}
			}
			if ok {
				n.items = append(n.items, item{call: id, shift: shift})
				i += len(def)
			} else {
				n.items = append(n.items, s.items[i])
				i++
			}
		}
		out[si] = n
	}
	return out
}

func unpackCheck(want, got []seq, parts [][]item) error {
	for i, s := range got {
		var x []item
		for _, it := range s.items {
			if it.call == 0 {
				x = append(x, it)
				continue
			}
			for _, q := range parts[it.call-1] {
				if q.Kind == Note {
					q.Note += it.shift
				}
				x = append(x, q)
			}
		}
		if len(x) != len(want[i].items) {
			return errors.New("tune: packing changed the tune (length)")
		}
		for j := range x {
			if x[j] != want[i].items[j] {
				return errors.New("tune: packing changed the tune")
			}
		}
	}
	return nil
}

// verify reads the bytes back and compares them with the bank.
func (b *Bank) verify(d []byte) error {
	back, err := Decode(d)
	if err != nil {
		return fmt.Errorf("tune: cannot read back the result: %w", err)
	}
	for i := range b.Tunes {
		want := b.Tunes[i].ready()
		for v := range 3 {
			g := back.Tunes[i].Voices[v]
			// a loop repeats the tempo in force; that adds a cut without changing the music
			if !equal(flat(want[v]), flat(g)) {
				return fmt.Errorf("tune: %q voice %d reads back differently", b.Tunes[i].Name, v)
			}
		}
	}
	return nil
}

type flatEvent struct {
	at int
	e  Event
}

// flat lists what happens at which tick, so that cut notes compare equal to whole ones.
func flat(v []Event) []flatEvent {
	var out []flatEvent
	at, resting := 0, false
	for _, e := range v {
		f := flatEvent{at: at, e: e}
		at += e.Ticks
		if e.Kind == Note && e.Tie {
			f.e.Ins = 0 // a tied note keeps the instrument it has
		}
		f.e.Ticks, f.e.Hz = 0, 0
		again := e.Kind == Keep || e.Kind == Rest && resting
		if e.Kind != Keep {
			resting = e.Kind == Rest
		}
		if again && e.Drum == 0 {
			continue
		}
		if again {
			f.e.Kind = Keep
		}
		out = append(out, f)
	}
	return append(out, flatEvent{at: at})
}

func equal(a, b []flatEvent) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Decode reads a stored bank. Tempos come from the PAL values.
func Decode(d []byte) (*Bank, error) {
	bad := errors.New("tune: the data is damaged")
	if len(d) < headerSize {
		return nil, bad
	}
	word := func(at int) int {
		if at < 0 || at+1 >= len(d) {
			return -1
		}
		return int(d[at]) | int(d[at+1])<<8
	}
	b := &Bank{}
	ins, arps, drums := word(0), word(2)+4, word(4)+1
	if ins < headerSize || arps < ins || drums < arps || drums > len(d) {
		return nil, bad
	}
	for a := ins; a+8 <= arps; a += 8 {
		b.Instruments = append(b.Instruments, Instrument{Wave: d[a], AD: d[a+1], SR: d[a+2], Pulse: d[a+3], Sweep: d[a+4], Vibrato: d[a+5], Attack: d[a+6], Pitch: d[a+7]})
	}
	for a := arps; a+4 <= drums; a += 4 {
		x := Arp{}
		for _, o := range d[a : a+4] {
			if o == 0x80 {
				break
			}
			x = append(x, int(int8(o)))
		}
		b.Arps = append(b.Arps, x)
	}
	hz := func(p int) float64 { return float64(p) / 65536 * sid.PAL.FrameRate() }
	for t := range int(d[6]) {
		h := headerSize + tuneSize*t
		if word(h+8) < 0 {
			return nil, bad
		}
		u := Tune{Loop: -1, Hz: hz(word(h + 6))}
		for v := range 3 {
			p := word(h + 2*v)
			if p == 0 {
				continue
			}
			at := map[int]int{} // stream position -> tick, at the top level
			ret, shift, dur, in, arp, drum, tie, tempo, tick := -1, 0, 0, 0, 0, 0, false, 0., 0
			for guard := 0; ; guard++ {
				if p < 0 || p >= len(d) || guard > 1<<20 {
					return nil, bad
				}
				if ret < 0 {
					at[p] = tick
				}
				c := d[p]
				p++
				var e Event
				switch {
				case c < cOff:
					e = Event{Kind: Note, Note: int(c) + shift, Ins: in, Arp: arp, Tie: tie}
				case c == cOff:
					e = Event{Kind: Rest}
				case c == cKeep:
					e = Event{Kind: Keep}
				case c == cEnd:
				case c == cJump:
					l, ok := at[word(p)]
					if !ok {
						return nil, bad
					}
					u.Loop = l
				case c == cCall, c == cCallT:
					if ret >= 0 || word(p) < 0 {
						return nil, bad
					}
					ret, shift = p+2, 0
					if c == cCallT {
						if p+2 >= len(d) {
							return nil, bad
						}
						shift = int(int8(d[p+2]))
						ret++
					}
					p = word(p)
					continue
				case c == cRet:
					p, ret, shift = ret, -1, 0
					continue
				case c == cDrum:
					if p >= len(d) {
						return nil, bad
					}
					drum = int(d[p])
					for len(b.Drums) < drum {
						b.Drums = append(b.Drums, Drum{})
					}
					p++
					continue
				case c == cTempo:
					tempo = hz(word(p))
					p += 4
					continue
				case c == cTie:
					tie = true
					continue
				case c >= cArp:
					arp = int(c & 31)
					continue
				case c >= cIns:
					in = int(c & 31)
					continue
				case c >= cDur:
					dur = int(c&63) + 1
					continue
				default:
					return nil, bad
				}
				if c == cEnd || c == cJump {
					break
				}
				e.Ticks, e.Drum, e.Hz = dur, drum, tempo
				drum, tie, tempo = 0, false, 0
				tick += dur
				u.Voices[v] = append(u.Voices[v], e)
			}
		}
		b.Tunes = append(b.Tunes, u)
	}
	return b, nil
}
