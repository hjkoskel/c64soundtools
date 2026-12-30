package arrange

import (
	"sort"
	"strings"

	"github.com/hjkoskel/c64soundtools/score"
	"github.com/hjkoskel/c64soundtools/sid"
	"github.com/hjkoskel/c64soundtools/tune"
)

// Sounds are the built-in SID instruments. Settings can name them or define new ones.
var Sounds = map[string]tune.Instrument{
	"lead":    {Wave: sid.Pulse, AD: 0x19, SR: 0xA8, Pulse: 0x60, Sweep: 0x18, Vibrato: 0x44},
	"soft":    {Wave: sid.Triangle, AD: 0x29, SR: 0xC8, Vibrato: 0x45},
	"brass":   {Wave: sid.Saw, AD: 0x39, SR: 0x99, Vibrato: 0x65},
	"strings": {Wave: sid.Saw, AD: 0x6A, SR: 0xA9, Vibrato: 0x45},
	"organ":   {Wave: sid.Pulse, AD: 0x00, SR: 0xD5, Pulse: 0x80},
	"reed":    {Wave: sid.Pulse, AD: 0x28, SR: 0xB7, Pulse: 0x30, Vibrato: 0x55},
	"pluck":   {Wave: sid.Pulse, AD: 0x0A, SR: 0x08, Pulse: 0x50, Sweep: 0x10},
	"bell":    {Wave: sid.Triangle, AD: 0x0B, SR: 0x0A},
	"bass":    {Wave: sid.Pulse, AD: 0x09, SR: 0x78, Pulse: 0x40, Sweep: 0x08},
	"tuba":    {Wave: sid.Triangle, AD: 0x18, SR: 0xC7},
	"chord":   {Wave: sid.Pulse, AD: 0x0A, SR: 0x68, Pulse: 0x80},
	"pad":     {Wave: sid.Saw, AD: 0x5A, SR: 0x89},
	"noise":   {Wave: sid.Noise, AD: 0x08, SR: 0x00},
}

// SoundNames lists Sounds in order.
func SoundNames() []string {
	var n []string
	for k := range Sounds {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

func frames(w byte, f ...byte) []tune.DrumFrame {
	var r []tune.DrumFrame
	for _, x := range f {
		r = append(r, tune.DrumFrame{Wave: w, Freq: x})
	}
	return r
}

// DrumSounds are the built-in drum programs.
var DrumSounds = map[score.DrumKind]tune.Drum{
	score.Kick:  {Name: "kick", SR: 0xF0, Frames: append(frames(sid.Noise, 0x30), frames(sid.Triangle, 0x12, 0x0B, 0x07, 0x05)...)},
	score.Snare: {Name: "snare", SR: 0xF0, Frames: append(frames(sid.Triangle, 0x18), frames(sid.Noise, 0x38, 0x34, 0x30, 0x2C)...)},
	score.Hat:   {Name: "hat", SR: 0x80, Frames: frames(sid.Noise, 0xF0, 0xE0)},
	score.Tom:   {Name: "tom", SR: 0xF0, Frames: frames(sid.Triangle, 0x1E, 0x18, 0x14, 0x10, 0x0D)},
	score.Crash: {Name: "crash", AD: 0x0A, SR: 0x00, Frames: frames(sid.Noise, 0xA0, 0x90, 0x98, 0x90, 0x94, 0x90, 0x92, 0x90, 0x90, 0x90)},
}

// which drum is heard when several fall together
var drumRank = map[score.DrumKind]int{score.Hat: 1, score.Tom: 2, score.Kick: 3, score.Crash: 4, score.Snare: 5}

// drumFor picks a drum for an instrument that is not one: by the brightness of its sample, else by
// the height of its notes.
func drumFor(in score.Instrument, pitch float64) score.DrumKind {
	switch {
	case in.Drum != score.NoDrum:
		return in.Drum
	case in.Bright > 1900:
		return score.Hat
	case in.Bright > 350:
		return score.Snare
	case in.Bright > 0 || pitch < 48:
		return score.Kick
	}
	return score.Snare
}

// soundFor picks a SID sound for an original instrument.
func soundFor(in score.Instrument, role Role) string {
	switch role {
	case Bass:
		if p := in.Program; p >= 40 && p < 80 || hasAny(in.Name, "tuba", "contrabas", "cello") {
			return "tuba"
		}
		return "bass"
	case Chords:
		return "chord"
	}
	switch p := in.Program; {
	case p == 45, p == 46: // pizzicato and harp are not like the other strings
		return "pluck"
	case p == 47, p >= 116 && p <= 118: // timpani and other drums with a pitch
		return "bell"
	}
	if p := in.Program; p >= 0 && !(p == 0 && in.Name != "") {
		return []string{"pluck", "bell", "organ", "pluck", "bass", "strings", "strings", "brass", "reed", "soft", "lead", "strings", "lead", "pluck", "bell", "noise"}[p>>3&15]
	}
	n := in.Name
	switch {
	case hasAny(n, "bas"):
		return "bass"
	case hasAny(n, "string", "pan", "choir", "vox", "voice", "breath", "pad"):
		return "strings"
	case hasAny(n, "bow", "brass", "trump", "trom", "horn", "sax"):
		return "brass"
	case hasAny(n, "piano", "pluck", "guit", "harp"):
		return "pluck"
	case hasAny(n, "bell", "beep", "glock", "vibra"):
		return "bell"
	case hasAny(n, "organ"):
		return "organ"
	case hasAny(n, "flute", "whistle"):
		return "soft"
	}
	if in.Seconds > 0 && in.Seconds < .5 {
		return "pluck"
	}
	return "lead"
}

func hasAny(s string, words ...string) bool {
	s = strings.ToLower(s)
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}
