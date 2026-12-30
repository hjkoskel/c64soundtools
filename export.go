package c64soundtools

import (
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"github.com/hjkoskel/c64soundtools/emit"
	"github.com/hjkoskel/c64soundtools/emu"
	"github.com/hjkoskel/c64soundtools/midi"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/psid"
	"github.com/hjkoskel/c64soundtools/sid"
)

// License is the licence of this library and of the 6502 players, to go with copies of them.
//
//go:embed LICENSE
var License string

// Form says how Export and Listen give a result.
type Form struct {
	Assembler emit.Dialect // for .asm; 64tass if empty
	Label     string       // name of the data in source code; empty leaves snd_music and so on
	Song      int          // for .prg and .wav, from 0
	Chip      sid.Chip     // for .wav
	System    sid.System   // for .wav
}

// Export gives the result in the form that a file extension stands for: .s (ca65), .asm, .h, .bin,
// .sid, .prg, .wav, and .toml for one sound effect or .mid for the notes of one tune. It is meant for
// projects with one kind of thing in them; use Files for a whole game.
func (b *Built) Export(ext string, f Form) ([]byte, error) {
	u := b.Unit()
	if f.Label != "" {
		for i := range u.Blocks {
			u.Blocks[i].Name = emit.Ident(f.Label)
		}
	}
	asm := func(d emit.Dialect) ([]byte, error) {
		s, err := u.Asm(d)
		return []byte(s), err
	}
	switch ext = strings.ToLower(ext); ext {
	case ".s", ".inc":
		return asm(emit.CA65)
	case ".asm", ".a":
		if f.Assembler == "" {
			f.Assembler = emit.Tass
		}
		return asm(f.Assembler)
	case ".h":
		return []byte(u.Header()), nil
	case ".bin":
		return u.Blocks[0].Data, nil
	case ".toml":
		if len(b.Effects) != 1 {
			return nil, errors.New("only sound effects can be written as .toml")
		}
		return []byte(FormatEffect(b.Effects[0], false)), nil
	case ".mid", ".midi":
		if len(b.Scores) != 1 {
			return nil, errors.New("only music can be written as MIDI")
		}
		return midi.Write(b.Scores[0])
	case ".sid", ".prg":
		p, err := b.image(f.Song)
		if err != nil {
			return nil, err
		}
		if ext == ".sid" {
			return p.Bytes(), nil
		}
		return player.PRG(p, f.Song)
	case ".wav":
		s, err := b.Listen(f, 44100)
		if err != nil {
			return nil, err
		}
		return s.WAV(), nil
	}
	return nil, fmt.Errorf("unknown kind of output %q", ext)
}

// Listen plays the result on the built-in emulator.
func (b *Built) Listen(f Form, rate int) (pcm.Sound, error) {
	p, err := b.image(f.Song)
	if err != nil {
		return pcm.Sound{}, err
	}
	sec := 0.
	switch {
	case b.Music != nil:
		sec = b.Bank.Tunes[f.Song].Seconds()
	case b.Sfx != nil:
		sec = b.Effects[f.Song].Seconds()
	default:
		sec = float64(b.Samples.Clips[f.Song].Samples) / float64(b.Samples.Rate)
	}
	return emu.Render(p, f.Song, f.Chip, f.System, rate, sec+.3)
}

// image is the .sid file of the first kind of thing there is.
func (b *Built) image(song int) (p *psid.File, err error) {
	switch {
	case b.Music != nil:
		p, err = player.Music(b.Music, b.info())
	case b.Sfx != nil:
		p, err = player.Effects(b.Sfx, len(b.Effects), b.info())
	default:
		p, err = player.Samples(b.Digi, len(b.Samples.Clips), b.info())
	}
	if err == nil && (song < 0 || song >= p.Songs) {
		err = fmt.Errorf("there are %d songs, no song %d", p.Songs, song+1)
	}
	return p, err
}
