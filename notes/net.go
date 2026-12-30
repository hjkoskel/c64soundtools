package notes

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sync"
)

// The network is Basic Pitch by Spotify (Bittner and others, 2022), under the Apache licence in
// model/LICENSE. model/export.py made graph.json and weights.bin from the original nmp.onnx.

//go:embed model/graph.json
var graphJSON []byte

//go:embed model/weights.bin
var weightBytes []byte

const (
	netRate   = 22050
	netWindow = 43844 // samples per run
	netFrames = 172   // frames per run
	netHop    = 256   // samples per frame
	keys      = 88    // piano keys, from A-0 (MIDI 21)
)

// tensor is an array with a shape.
type tensor struct {
	shape []int
	data  []float32
}

type node struct {
	Op   string         `json:"op"`
	In   []string       `json:"i"`
	Out  []string       `json:"o"`
	Attr map[string]any `json:"a"`
}

type network struct {
	nodes  []node
	consts map[string]*tensor
	input  string
	output []string
	last   map[string]int // the last node that needs a value
}

var loadNet = sync.OnceValues(func() (*network, error) {
	var g struct {
		Init map[string]struct {
			Shape  []int `json:"shape"`
			Off, N int
		} `json:"init"`
		Nodes []node   `json:"nodes"`
		Inp   string   `json:"inp"`
		Out   []string `json:"out"`
	}
	if err := json.Unmarshal(graphJSON, &g); err != nil {
		return nil, fmt.Errorf("notes: the network is damaged: %w", err)
	}
	w := make([]float32, len(weightBytes)/4)
	for i := range w {
		w[i] = math.Float32frombits(binary.LittleEndian.Uint32(weightBytes[4*i:]))
	}
	slices.Sort(g.Out) // 0: pitch in thirds of a semitone, 1: notes, 2: note starts
	n := &network{nodes: g.Nodes, consts: map[string]*tensor{}, input: g.Inp, output: g.Out, last: map[string]int{}}
	for k, i := range g.Init {
		if i.Off+i.N > len(w) {
			return nil, fmt.Errorf("notes: the network's weights are cut short")
		}
		n.consts[k] = &tensor{i.Shape, w[i.Off : i.Off+i.N]}
	}
	for i, x := range g.Nodes {
		for _, k := range x.In {
			n.last[k] = i
		}
	}
	for _, k := range g.Out {
		n.last[k] = len(g.Nodes)
	}
	return n, nil
})

func size(s []int) int {
	n := 1
	for _, x := range s {
		n *= x
	}
	return n
}

func strides(s []int) []int {
	r := make([]int, len(s))
	n := 1
	for i := len(s) - 1; i >= 0; i-- {
		r[i] = n
		n *= s[i]
	}
	return r
}

func (t *tensor) ints() []int {
	r := make([]int, len(t.data))
	for i, v := range t.data {
		r[i] = int(v)
	}
	return r
}

func (n *node) ints(name string) []int {
	v, ok := n.Attr[name].([]any)
	if !ok {
		return nil
	}
	r := make([]int, len(v))
	for i := range v {
		f, _ := v[i].(float64)
		r[i] = int(f)
	}
	return r
}

func (n *node) int(name string, def int) int {
	if v, ok := n.Attr[name].(float64); ok {
		return int(v)
	}
	return def
}

// each calls f with every index of a shape, in order.
func each(s []int, f func(at []int, k int)) {
	at := make([]int, len(s))
	for k := range size(s) {
		f(at, k)
		for d := len(s) - 1; d >= 0; d-- {
			if at[d]++; at[d] < s[d] {
				break
			}
			at[d] = 0
		}
	}
}

// pick makes a tensor whose element at position p is a's element at off + the sum of p*step.
func pick(a *tensor, shape []int, off int, step []int) *tensor {
	r := &tensor{shape, make([]float32, size(shape))}
	if len(r.data) == 0 {
		return r
	}
	last := len(shape) - 1
	n, st := shape[last], step[last]
	each(shape[:last], func(at []int, k int) {
		o := off
		for d, x := range at {
			o += x * step[d]
		}
		row := r.data[k*n : (k+1)*n]
		if st == 1 {
			copy(row, a.data[o:o+n])
			return
		}
		for i := range row {
			row[i] = a.data[o]
			o += st
		}
	})
	return r
}

func unary(a *tensor, f func(float32) float32) *tensor {
	r := &tensor{a.shape, make([]float32, len(a.data))}
	for i, v := range a.data {
		r.data[i] = f(v)
	}
	return r
}

func binary2(a, b *tensor, f func(x, y float32) float32) *tensor {
	n := max(len(a.shape), len(b.shape))
	pad := func(s []int) []int {
		r := make([]int, n)
		for i := range r {
			r[i] = 1
		}
		copy(r[n-len(s):], s)
		return r
	}
	sa, sb := pad(a.shape), pad(b.shape)
	o := make([]int, n)
	for i := range o {
		o[i] = max(sa[i], sb[i])
	}
	r := &tensor{o, make([]float32, size(o))}
	switch {
	case len(a.data) == len(r.data) && len(b.data) == len(r.data):
		for i := range r.data {
			r.data[i] = f(a.data[i], b.data[i])
		}
	case len(a.data) == len(r.data) && len(b.data) == 1:
		for i := range r.data {
			r.data[i] = f(a.data[i], b.data[0])
		}
	default:
		ta, tb := strides(sa), strides(sb)
		for d := range o {
			if sa[d] == 1 {
				ta[d] = 0
			}
			if sb[d] == 1 {
				tb[d] = 0
			}
		}
		each(o, func(at []int, k int) {
			x, y := 0, 0
			for d, v := range at {
				x += v * ta[d]
				y += v * tb[d]
			}
			r.data[k] = f(a.data[x], b.data[y])
		})
	}
	return r
}

func conv(x, w, b *tensor, stride, pads []int) *tensor {
	C, H, W := x.shape[1], x.shape[2], x.shape[3]
	O, kh, kw := w.shape[0], w.shape[2], w.shape[3]
	oh := (H+pads[0]+pads[2]-kh)/stride[0] + 1
	ow := (W+pads[1]+pads[3]-kw)/stride[1] + 1
	r := &tensor{[]int{1, O, oh, ow}, make([]float32, O*oh*ow)}
	for o := range O {
		for i := range oh {
			row := r.data[(o*oh+i)*ow : (o*oh+i+1)*ow]
			if b != nil {
				for j := range row {
					row[j] = b.data[o]
				}
			}
			for c := range C {
				for q := range kh {
					y := i*stride[0] + q - pads[0]
					if y < 0 || y >= H {
						continue
					}
					in := x.data[(c*H+y)*W : (c*H+y+1)*W]
					ke := w.data[((o*C+c)*kh+q)*kw : ((o*C+c)*kh+q+1)*kw]
					for j := range row {
						a := j*stride[1] - pads[1]
						lo, hi := max(0, -a), min(kw, W-a)
						if lo >= hi {
							continue
						}
						k, p := ke[lo:hi], in[a+lo:a+hi]
						var s, s1, s2, s3 float32
						for len(k) >= 4 && len(p) >= 4 {
							s += k[0] * p[0]
							s1 += k[1] * p[1]
							s2 += k[2] * p[2]
							s3 += k[3] * p[3]
							k, p = k[4:], p[4:]
						}
						for n := range k {
							s += k[n] * p[n]
						}
						row[j] += s + s1 + s2 + s3
					}
				}
			}
		}
	}
	return r
}

// run gives the outputs for one window of sound.
func (g *network) run(x []float32) (out []*tensor, err error) {
	step := ""
	defer func() {
		if e := recover(); e != nil {
			out, err = nil, fmt.Errorf("notes: the network failed at %s: %v", step, e)
		}
	}()
	v := map[string]*tensor{g.input: {[]int{1, len(x), 1}, x}}
	get := func(k string) *tensor {
		if t := v[k]; t != nil {
			return t
		}
		return g.consts[k]
	}
	for i := range g.nodes {
		n := &g.nodes[i]
		step = n.Op
		in := make([]*tensor, len(n.In))
		for k, name := range n.In {
			in[k] = get(name)
		}
		v[n.Out[0]] = n.eval(in)
		for _, k := range n.In {
			if g.last[k] == i {
				delete(v, k)
			}
		}
	}
	for _, k := range g.output {
		out = append(out, get(k))
	}
	return out, nil
}

func (n *node) eval(in []*tensor) *tensor {
	a := in[0]
	switch n.Op {
	case "Reshape":
		s := in[1].ints()
		known, open := 1, -1
		for i := range s {
			if s[i] == 0 {
				s[i] = a.shape[i]
			}
			if s[i] < 0 {
				open = i
			} else {
				known *= s[i]
			}
		}
		if open >= 0 {
			s[open] = len(a.data) / known
		}
		return &tensor{s, a.data}
	case "Unsqueeze":
		s := append([]int(nil), a.shape...)
		for _, x := range in[1].ints() {
			if x < 0 {
				x += len(s) + 1
			}
			s = append(s[:x], append([]int{1}, s[x:]...)...)
		}
		return &tensor{s, a.data}
	case "Conv":
		p := n.ints("pads")
		if p == nil {
			p = []int{0, 0, 0, 0}
		}
		var b *tensor
		if len(in) > 2 {
			b = in[2]
		}
		return conv(a, in[1], b, n.ints("strides"), p)
	case "Pad":
		return n.pad(in)
	case "Slice":
		return slice(in)
	case "Concat":
		x := n.int("axis", 0)
		if x < 0 {
			x += len(a.shape)
		}
		s := append([]int(nil), a.shape...)
		s[x] = 0
		for _, t := range in {
			s[x] += t.shape[x]
		}
		r := &tensor{s, make([]float32, 0, size(s))}
		for o := range size(s[:x]) {
			for _, t := range in {
				m := size(t.shape[x:])
				r.data = append(r.data, t.data[o*m:(o+1)*m]...)
			}
		}
		return r
	case "Transpose":
		p := n.ints("perm")
		s, t, st := make([]int, len(p)), make([]int, len(p)), strides(a.shape)
		for i, x := range p {
			s[i], t[i] = a.shape[x], st[x]
		}
		return pick(a, s, 0, t)
	case "Neg":
		return unary(a, func(x float32) float32 { return -x })
	case "Relu":
		return unary(a, func(x float32) float32 { return max(x, 0) })
	case "Sqrt":
		return unary(a, func(x float32) float32 { return float32(math.Sqrt(float64(x))) })
	case "Log":
		return unary(a, func(x float32) float32 { return float32(math.Log(float64(x))) })
	case "Sigmoid":
		return unary(a, func(x float32) float32 { return float32(1 / (1 + math.Exp(-float64(x)))) })
	case "Mul":
		return binary2(a, in[1], func(x, y float32) float32 { return x * y })
	case "Add":
		return binary2(a, in[1], func(x, y float32) float32 { return x + y })
	case "Sub":
		return binary2(a, in[1], func(x, y float32) float32 { return x - y })
	case "Div":
		return binary2(a, in[1], func(x, y float32) float32 { return x / y })
	case "Equal":
		return binary2(a, in[1], func(x, y float32) float32 {
			if x == y {
				return 1
			}
			return 0
		})
	case "Where":
		second := func(x, y float32) float32 { return y }
		c, t := binary2(in[2], a, second), binary2(in[2], in[1], second)
		r := binary2(in[2], a, func(x, y float32) float32 { return x })
		for i := range r.data {
			if c.data[i] != 0 {
				r.data[i] = t.data[i]
			}
		}
		return r
	case "ReduceSum", "ReduceMin", "ReduceMax":
		return n.reduce(in)
	}
	panic("unknown operation")
}

func (n *node) pad(in []*tensor) *tensor {
	a, p := in[0], in[1].ints()
	dims := len(a.shape)
	s := make([]int, dims)
	for i := range s {
		s[i] = a.shape[i] + p[i] + p[i+dims]
	}
	var fill float32
	if len(in) > 2 && in[2] != nil && len(in[2].data) > 0 {
		fill = in[2].data[0]
	}
	reflect := n.Attr["mode"] == "reflect"
	st := strides(a.shape)
	r := &tensor{s, make([]float32, size(s))}
	each(s, func(at []int, k int) {
		o := 0
		for d, q := range at {
			q -= p[d]
			if q < 0 || q >= a.shape[d] {
				if !reflect {
					r.data[k] = fill
					return
				}
				if q < 0 {
					q = -q
				} else {
					q = 2*a.shape[d] - 2 - q
				}
			}
			o += q * st[d]
		}
		r.data[k] = a.data[o]
	})
	return r
}

func slice(in []*tensor) *tensor {
	a, from, to := in[0], in[1].ints(), in[2].ints()
	axes, by := make([]int, len(from)), make([]int, len(from))
	for i := range axes {
		axes[i], by[i] = i, 1
	}
	if len(in) > 3 && in[3] != nil {
		axes = in[3].ints()
	}
	if len(in) > 4 {
		by = in[4].ints()
	}
	s, st, off := append([]int(nil), a.shape...), strides(a.shape), 0
	for i, x := range axes {
		if x < 0 {
			x += len(s)
		}
		n := a.shape[x]
		f, t := from[i], to[i]
		if f < 0 {
			f += n
		}
		if t < 0 {
			t += n
		}
		f, t = min(max(f, 0), n), min(max(t, 0), n)
		off += f * st[x]
		s[x] = max((t-f+by[i]-1)/by[i], 0)
		st[x] *= by[i]
	}
	return pick(a, s, off, st)
}

func (n *node) reduce(in []*tensor) *tensor {
	a := in[0]
	axes := n.ints("axes")
	if axes == nil && len(in) > 1 {
		axes = in[1].ints()
	}
	s := append([]int(nil), a.shape...)
	if axes == nil {
		for i := range s {
			s[i] = 1
		}
	}
	for _, x := range axes {
		if x < 0 {
			x += len(s)
		}
		s[x] = 1
	}
	r := &tensor{s, make([]float32, size(s))}
	first := float32(0)
	switch n.Op {
	case "ReduceMin":
		first = float32(math.Inf(1))
	case "ReduceMax":
		first = float32(math.Inf(-1))
	}
	for i := range r.data {
		r.data[i] = first
	}
	st := strides(s)
	each(a.shape, func(at []int, k int) {
		o := 0
		for d, z := range at {
			if s[d] > 1 {
				o += z * st[d]
			}
		}
		switch n.Op {
		case "ReduceSum":
			r.data[o] += a.data[k]
		case "ReduceMin":
			r.data[o] = min(r.data[o], a.data[k])
		default:
			r.data[o] = max(r.data[o], a.data[k])
		}
	})
	if n.int("keepdims", 1) == 0 {
		var q []int
		for i, z := range a.shape {
			if s[i] != 1 || z == 1 {
				q = append(q, z)
			}
		}
		if size(q) == len(r.data) {
			r.shape = q
		}
	}
	return r
}
