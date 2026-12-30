package pcm

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// Time is a position in a recording. As text it is written like a time.Duration: "1400ms", "2.5s"
// or "1m10s". The unit is required. It works as a command line flag and in TOML and JSON.
type Time time.Duration

func (t Time) String() string { return time.Duration(t).String() }

// Set reads the text form.
func (t *Time) Set(s string) error {
	d, err := time.ParseDuration(s)
	if err != nil {
		return errors.New("a time is a number with its unit, such as 1400ms, 2.5s or 1m10s")
	}
	if d < 0 {
		return errors.New("a time cannot be negative")
	}
	*t = Time(d)
	return nil
}

func (t Time) MarshalText() ([]byte, error)     { return []byte(t.String()), nil }
func (t *Time) UnmarshalText(text []byte) error { return t.Set(string(text)) }

// Range is a part of a recording. The zero value is all of it.
type Range struct {
	Start Time `toml:"start,omitzero" json:"start,omitzero"`
	End   Time `toml:"end,omitzero" json:"end,omitzero"` // counted from the beginning of the recording; 0 is its end
}

// Cut gives a part of a recording. An end after the end of the recording is fine, a start is not.
func (s Sound) Cut(r Range) (Sound, error) {
	if r == (Range{}) {
		return s, nil
	}
	if r.Start < 0 || r.End < 0 {
		return Sound{}, errors.New("pcm: a time cannot be negative")
	}
	if r.End != 0 && r.End <= r.Start {
		return Sound{}, fmt.Errorf("pcm: the end, %v, must be after the start, %v", r.End, r.Start)
	}
	at := func(t Time) int {
		return int(min(math.Round(time.Duration(t).Seconds()*float64(s.Rate)), float64(len(s.Samples))))
	}
	a, b := at(r.Start), len(s.Samples)
	if r.End != 0 {
		b = at(r.End)
	}
	if a >= len(s.Samples) {
		return Sound{}, fmt.Errorf("pcm: the start, %v, is after the end of the recording, which is %.2f s long", r.Start, s.Seconds())
	}
	if a >= b {
		return Sound{}, fmt.Errorf("pcm: there is nothing between %v and %v", r.Start, r.End)
	}
	return Sound{s.Rate, s.Samples[a:b:b]}, nil
}
