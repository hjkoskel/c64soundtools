package notes

import (
	"math"
	"slices"
)

// beats gives the frames of the beats, fractions included, from before the start to after the end.
// It finds a steady tempo and then follows small changes.
func (h *Heard) beats(bpm float64) []float64 {
	n := len(h.On)
	// how much starts at each frame
	hit := make([]float64, n)
	for f := range hit {
		for k := range keys {
			if v := float64(h.Struck[f][k]); v > .1 {
				hit[f] += v
			}
		}
	}
	// against the local average, so that quiet parts count as well
	const around = 86
	sum := make([]float64, n+1)
	for f, v := range hit {
		sum[f+1] = sum[f] + v
	}
	env := make([]float64, n)
	for f := range env {
		a, b := max(f-around, 0), min(f+around, n)
		env[f] = max(hit[f]/((sum[b]-sum[a])/float64(b-a)+.05)-.5, 0)
	}
	at := func(x float64) float64 { // smooth reading between the frames
		i := int(math.Floor(x))
		s := 0.
		for k := i - 2; k <= i+3; k++ {
			if k >= 0 && k < n {
				d := (x - float64(k)) / 1.2
				s += env[k] * math.Exp(-d*d/2)
			}
		}
		return s
	}
	period := 60 * FrameRate / bpm
	if bpm <= 0 {
		period = tempo(env)
	}
	if period*4 > float64(n) { // too short to find a beat
		period = 60 * FrameRate / 120
		if bpm > 0 {
			period = 60 * FrameRate / bpm
		}
	}
	// a comb over the whole recording gives the exact period and the first beat
	best, bp, b0 := -1., period, 0.
	span := .03
	if bpm > 0 {
		span = .005
	}
	step := period * .1 / (float64(n)/period + 1) // a tenth of a beat at the end
	step = max(step, period*span/200)
	for p := period * (1 - span); p <= period*(1+span); p += step {
		for ph := 0.; ph < p; ph += 1.5 {
			s, c := 0., 0
			for x := ph; x < float64(n); x += p {
				s += at(x) + .35*at(x+p/2)
				c++
			}
			if s /= float64(c); s > best {
				best, bp, b0 = s, p, ph
			}
		}
	}
	// Follow the beat through small changes: the chain of beats that hits most starts while the
	// distances stay close to the period (Ellis, 2007).
	mean, dev := 0., 0.
	smooth := make([]float64, n)
	for f := range smooth {
		smooth[f] = at(float64(f))
		mean += smooth[f] / float64(n)
	}
	for _, v := range smooth {
		dev += (v - mean) * (v - mean) / float64(n)
	}
	dev = math.Sqrt(dev) + 1e-9
	tight := 300.
	if bpm > 0 {
		tight = 1500
	}
	sums, from := make([]float64, n), make([]int, n)
	lo, hi := int(bp*.8), int(bp*1.25)+1
	for f := range sums {
		sums[f], from[f] = smooth[f]/dev, -1
		if f < hi {
			d := (float64(f) - b0) / bp
			d -= math.Round(d)
			sums[f] -= 8 * d * d
		}
		best := math.Inf(-1)
		for d := lo; d <= hi && d <= f; d++ {
			l := math.Log(float64(d) / bp)
			if v := sums[f-d] - tight*l*l; v > best {
				best, from[f] = v, f-d
			}
		}
		if from[f] >= 0 && best > 0 {
			sums[f] = smooth[f]/dev + best
		} else {
			from[f] = -1
		}
	}
	last := n - 1
	for f := max(n-hi, 0); f < n; f++ {
		if sums[f] > sums[last] {
			last = f
		}
	}
	var found []float64
	for f := last; f >= 0; f = from[f] {
		found = append(found, float64(f))
	}
	slices.Reverse(found)
	if len(found) < 4 {
		found = found[:0]
		for x := b0; x < float64(n) || len(found) < 2; x += bp {
			found = append(found, x)
		}
	}
	// frames are coarse, and players are more even than single hits: average over the neighbours
	even := append([]float64(nil), found...)
	for i := 2; i+2 < len(found); i++ {
		even[i] = (found[i-2] + 2*found[i-1] + 3*found[i] + 2*found[i+1] + found[i+2]) / 9
	}
	// go on evenly to both ends
	head, tail := even[1]-even[0], even[len(even)-1]-even[len(even)-2]
	for even[0] > 0 {
		even = append([]float64{even[0] - head}, even...)
	}
	for even[len(even)-1] < float64(n) {
		even = append(even, even[len(even)-1]+tail)
	}
	return even
}

// tempo finds the frames per beat: the delay at which the starts repeat best, near 110 beats per
// minute if there is a choice.
func tempo(env []float64) float64 {
	n := len(env)
	mean := 0.
	for _, v := range env {
		mean += v / float64(n)
	}
	limit := min(n-1, 690) // 8 seconds
	ac := make([]float64, limit+1)
	for d := range ac {
		for f := 0; f+d < n; f++ {
			ac[d] += (env[f] - mean) * (env[f+d] - mean)
		}
		ac[d] /= float64(n - d)
	}
	get := func(x float64) float64 {
		i := int(x)
		if i+1 > limit {
			return 0
		}
		m := ac[i] + (ac[i+1]-ac[i])*(x-float64(i))
		if i > 0 { // starts are rarely exact
			m = max(m, ac[i-1]*.9)
		}
		return m
	}
	best, bp := math.Inf(-1), FrameRate/2
	for bpm := 55.; bpm <= 200; bpm *= 1.005 {
		p := 60 * FrameRate / bpm
		s := get(p) + .7*get(2*p) + .5*get(4*p) + .3*get(3*p) + .5*get(p/2)
		l := math.Log2(bpm / 110)
		if s *= math.Exp(-l * l / 1.6); s > best {
			best, bp = s, p
		}
	}
	return bp
}
