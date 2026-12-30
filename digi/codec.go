package digi

import (
	"math"
	"math/rand/v2"
	"sync"

	"github.com/hjkoskel/c64soundtools/dsp"
)

// stepEncode finds the best steps by dynamic programming: for every block and every pair of step
// sizes, the best way through the 16 levels. A greedy coder is several dB worse.
func stepEncode(x []float64) []byte {
	const n = 32
	type choice struct {
		a, b, from uint8
		path       uint64
	}
	const far = float32(1e30)
	blocks := (len(x) + n - 1) / n
	best := make([][16]choice, blocks)
	var cost [16]float32
	for i := range cost {
		cost[i] = far
	}
	cost[8] = 0
	for k := range blocks {
		y := x[k*n : min((k+1)*n, len(x))]
		var next [16]float32
		for i := range next {
			next[i] = far
		}
		for a := range 16 {
			for b := a; b < 16; b++ {
				cur := cost
				var from, code [n][16]uint8
				for i, v := range y {
					var nx [16]float32
					for s := range nx {
						nx[s] = far
					}
					for e, d := range [4]int{a, -a, b, -b} {
						for s := max(0, -d); s < min(16, 16-d); s++ {
							if t := s + d; cur[s] < nx[t] {
								nx[t] = cur[s]
								from[i][t], code[i][t] = uint8(s), uint8(e)
							}
						}
					}
					for s := range nx {
						d := float32(v) - float32(s)
						nx[s] += d * d
					}
					cur = nx
				}
				for s := range cur {
					if cur[s] >= next[s] {
						continue
					}
					next[s] = cur[s]
					c := choice{a: uint8(a), b: uint8(b)}
					t := uint8(s)
					for i := len(y) - 1; i >= 0; i-- {
						c.path |= uint64(code[i][t]) << (2 * i)
						t = from[i][t]
					}
					c.from = t
					best[k][s] = c
				}
			}
		}
		cost = next
	}
	s := 0
	for i := range cost {
		if cost[i] < cost[s] {
			s = i
		}
	}
	way := make([]choice, blocks)
	for k := blocks - 1; k >= 0; k-- {
		way[k] = best[k][s]
		s = int(way[k].from)
	}
	var out []byte
	for k, c := range way {
		out = append(out, c.a<<4|c.b)
		m := min(n, len(x)-k*n)
		for i := 0; i < m; i += 4 {
			out = append(out, byte(c.path>>(2*i)))
		}
	}
	return out
}

// vqEncode trains a codebook of 256 words of length samples (k-means) and stores every clip as the
// numbers of its words. The result only depends on the input.
func vqEncode(x [][]float64, length, rounds int) (book []byte, data [][]byte) {
	var v []float32 // all words, one after the other
	var count []int
	for _, c := range x {
		n := (len(c) + length - 1) / length
		count = append(count, n)
		for i := range n * length {
			s := 7.5
			if i < len(c) {
				s = c[i]
			}
			v = append(v, float32(s))
		}
	}
	n := len(v) / length
	word := func(i int) []float32 { return v[i*length : (i+1)*length] }
	rnd := rand.New(rand.NewPCG(1, 2))
	cb := make([]float32, pages*length)
	near := make([]float32, n) // distance to the nearest word so far
	for i := range near {
		near[i] = math.MaxFloat32
	}
	pick := rnd.IntN(n)
	for k := range pages { // k-means++: start with words that are far from each other
		c := cb[k*length : (k+1)*length]
		copy(c, word(pick))
		dsp.Parallel(n, 4096, func(a, b int) {
			for i := a; i < b; i++ {
				near[i] = min(near[i], distance(word(i), c, near[i]))
			}
		})
		sum := 0.
		for _, d := range near {
			sum += float64(d)
		}
		r := rnd.Float64() * sum
		pick = rnd.IntN(n)
		for i, d := range near {
			if r -= float64(d); r < 0 {
				pick = i
				break
			}
		}
	}
	idx := make([]uint8, n)
	assign := func() (total float64) {
		var mu sync.Mutex
		dsp.Parallel(n, 512, func(a, b int) {
			sum := 0.
			for i := a; i < b; i++ {
				w := word(i)
				k := int(idx[i]) // the last choice is a good first bound
				d := distance(w, cb[k*length:(k+1)*length], math.MaxFloat32)
				for j := range pages {
					if e := distance(w, cb[j*length:(j+1)*length], d); e < d {
						d, k = e, j
					}
				}
				idx[i], near[i] = uint8(k), d
				sum += float64(d)
			}
			mu.Lock()
			total += sum
			mu.Unlock()
		})
		return total
	}
	last := math.Inf(1)
	for range rounds {
		total := assign()
		if total > last*.9999 {
			break
		}
		last = total
		sum := make([]float64, len(cb))
		num := make([]int, pages)
		for i, k := range idx {
			num[k]++
			for j, s := range word(i) {
				sum[int(k)*length+j] += float64(s)
			}
		}
		for k := range pages {
			if num[k] == 0 { // an unused word moves to where the error is largest
				far := 0
				for i, d := range near {
					if d > near[far] {
						far = i
					}
				}
				near[far] = 0
				copy(cb[k*length:], word(far))
				continue
			}
			for j := range length {
				cb[k*length+j] = float32(sum[k*length+j] / float64(num[k]))
			}
		}
	}
	for i, s := range cb { // the chip only has whole levels
		cb[i] = min(max(float32(math.Round(float64(s))), 0), 15)
	}
	assign()
	book = make([]byte, len(cb))
	for k := range pages {
		for j := range length {
			book[j*pages+k] = byte(cb[k*length+j])
		}
	}
	at := 0
	for _, c := range count {
		data = append(data, append([]byte(nil), idx[at:at+c]...))
		at += c
	}
	return book, data
}

// distance is the squared distance; it may stop early once it is larger than limit.
func distance(a, b []float32, limit float32) float32 {
	b = b[:len(a)]
	s := float32(0)
	for i, x := range a {
		d := x - b[i]
		s += d * d
		if s > limit {
			return s
		}
	}
	return s
}
