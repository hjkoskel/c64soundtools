package pcm

import (
	"strings"
	"testing"
	"time"
)

func TestTime(t *testing.T) {
	for s, want := range map[string]time.Duration{"1400ms": 1400 * time.Millisecond, "2.5s": 2500 * time.Millisecond, "1m10s": 70 * time.Second, "0": 0, "250us": 250 * time.Microsecond} {
		var v Time
		if err := v.Set(s); err != nil || time.Duration(v) != want {
			t.Errorf("%q gives %v, %v", s, v, err)
		}
		var again Time
		if x, _ := v.MarshalText(); again.UnmarshalText(x) != nil || again != v {
			t.Errorf("%q is written as %s, which gives %v", s, x, again)
		}
	}
	for _, s := range []string{"1400", "1.5", "", "abc", "-1s", "1,5s"} {
		v := Time(7)
		if err := v.Set(s); err == nil || v != 7 {
			t.Errorf("%q was accepted as %v", s, v)
		}
	}
}

func TestCut(t *testing.T) {
	s := Sound{Rate: 1000, Samples: make([]float64, 3000)} // 3 s; every sample is its own number
	for i := range s.Samples {
		s.Samples[i] = float64(i)
	}
	ms := func(n int) Time { return Time(time.Duration(n) * time.Millisecond) }
	for _, c := range []struct {
		r        Range
		from, to int
		err      string
	}{
		{Range{}, 0, 3000, ""}, {Range{Start: ms(1400)}, 1400, 3000, ""}, {Range{End: ms(1400)}, 0, 1400, ""},
		{Range{ms(1400), ms(2000)}, 1400, 2000, ""}, {Range{ms(1400), ms(99000)}, 1400, 3000, ""},
		{Range{ms(2000), ms(1400)}, 0, 0, "after the start"}, {Range{ms(1400), ms(1400)}, 0, 0, "after the start"},
		{Range{Start: ms(3000)}, 0, 0, "3.00 s long"}, {Range{Start: -5}, 0, 0, "negative"},
		{Range{ms(1000), ms(1000) + 10}, 0, 0, "nothing between"},
	} {
		got, err := s.Cut(c.r)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%v gives %v, want %q", c.r, err, c.err)
			}
			continue
		}
		if err != nil || got.Rate != 1000 || len(got.Samples) != c.to-c.from || got.Samples[0] != float64(c.from) {
			t.Errorf("%v gives %d samples, %v", c.r, len(got.Samples), err)
		}
	}
	part, _ := s.Cut(Range{End: ms(10)})
	if _ = append(part.Samples, -1); s.Samples[10] != 10 {
		t.Error("adding to a part changes the recording")
	}
}
