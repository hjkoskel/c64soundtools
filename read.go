// Package c64soundtools converts music and sounds to forms that are easy to use on the SID chip of
// a Commodore 64. This package has the whole way from files to finished data; the packages below it
// do one job each and can be used on their own:
//
//	pcm       reads wav, mp3, ogg and flac
//	module    reads MOD and S3M          midi   reads and writes MIDI
//	notes     finds the notes in a recording
//	score     music as notes, whatever it came from
//	arrange   fits a score into three voices
//	tune      the compact music format
//	sfx       sound effects, also fitted to recordings
//	digi      samples: pcm4, codebook and 2-bit steps
//	player    the 6502 players, .sid and .prg files
//	emit      source code for assemblers and C
//	emu       a small C64 for previews and checks
//
// Nothing here touches files, starts programs or needs C code: data goes in and out as bytes. That
// is why the packages also work in a browser, as WebAssembly.
package c64soundtools

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/hjkoskel/c64soundtools/midi"
	"github.com/hjkoskel/c64soundtools/module"
	"github.com/hjkoskel/c64soundtools/notes"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/score"
)

// Kind is what a file contains.
type Kind string

const (
	Unknown Kind = ""
	Module  Kind = "module" // MOD, S3M
	MIDI    Kind = "midi"
	Sound   Kind = "sound" // wav, mp3, ogg, flac
	SID     Kind = "sid"
)

// KindOf looks at the contents of a file.
func KindOf(data []byte) Kind {
	switch {
	case module.Is(data):
		return Module
	case bytes.HasPrefix(data, []byte("MThd")):
		return MIDI
	case bytes.HasPrefix(data, []byte("PSID")), bytes.HasPrefix(data, []byte("RSID")):
		return SID
	case pcm.Format(data) != "":
		return Sound
	}
	return Unknown
}

// ReadOptions are for ReadMusic; every field matters only for its kind of file.
type ReadOptions struct {
	Module   module.Options
	Part     pcm.Range // the part of a recording to use
	Notes    notes.Options
	Progress func(float64) // for recordings, which take a while
}

var errPart = errors.New("start and end times are only for recordings (wav, mp3, ogg, flac)")

// ReadMusic makes a score of any music file. In a recording it has to find the notes itself; then
// there is a report, too.
func ReadMusic(data []byte, o ReadOptions) (*score.Score, *notes.Report, error) {
	kind := KindOf(data)
	if (kind == Module || kind == MIDI) && o.Part != (pcm.Range{}) {
		return nil, nil, errPart
	}
	switch kind {
	case Module:
		s, err := module.Read(data, o.Module)
		return s, nil, err
	case MIDI:
		s, err := midi.Read(data)
		return s, nil, err
	case Sound:
		s, err := pcm.Decode(data)
		if err != nil {
			return nil, nil, err
		}
		if s, err = s.Cut(o.Part); err != nil {
			return nil, nil, err
		}
		h, err := notes.Listen(s, o.Progress)
		if err != nil {
			return nil, nil, err
		}
		sc, rep, err := h.Score(o.Notes)
		return sc, &rep, err
	}
	return nil, nil, fmt.Errorf("this is not music in a known format (mod, s3m, mid, wav, mp3, ogg, flac)")
}
