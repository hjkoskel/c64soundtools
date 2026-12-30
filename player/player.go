// Package player holds the C64 side: the 6502 players, assembled and as source, and the functions
// that join them with data into files a C64 or a SID player can run.
package player

import (
	"embed"
	"errors"
	"io/fs"

	"github.com/hjkoskel/c64soundtools/psid"
	"github.com/hjkoskel/c64soundtools/sid"
)

//go:embed bin/music.bin
var musicBin []byte

//go:embed bin/sfx.bin
var sfxBin []byte

//go:embed bin/digi.bin
var digiBin []byte

//go:embed src/snd.s src/snd.h src/music.s src/sfx.s src/digi.s
var source embed.FS

const base = 0x1000

// HardFrames is how many frames after its tick a note starts: the player first silences the
// envelope, so that it always starts the same way.
const HardFrames = 2

// Source is the ca65 source of the players (snd.s, music.s, sfx.s and digi.s) and their C header.
func Source() fs.FS {
	f, err := fs.Sub(source, "src")
	if err != nil {
		panic(err)
	}
	return f
}

// Info is the text part of a .sid file.
type Info struct{ Title, Author, Released string }

func image(bin, data []byte, songs int, in Info) (*psid.File, error) {
	if songs < 1 || songs > 256 {
		return nil, errors.New("player: a .sid file holds 1 to 256 songs")
	}
	d := append(append([]byte(nil), bin...), data...)
	if base+len(d) > 0xD000 {
		return nil, errors.New("player: too much data for a .sid file (about 48 KB fit)")
	}
	return &psid.File{Title: in.Title, Author: in.Author, Released: in.Released,
		Load: base, Init: base, Play: base + 3, Songs: songs, Start: 1,
		Systems: []sid.System{sid.PAL, sid.NTSC}, Chips: []sid.Chip{sid.MOS6581, sid.MOS8580}, Data: d}, nil
}

// Music makes a .sid file from a bank of tunes (tune.Bank.Encode).
func Music(bank []byte, in Info) (*psid.File, error) {
	if len(bank) < 8 {
		return nil, errors.New("player: no tunes")
	}
	return image(musicBin, bank, int(bank[6]), in)
}

// Effects makes a .sid file from sound effects (sfx.Encode); each effect is a song.
func Effects(data []byte, count int, in Info) (*psid.File, error) {
	return image(sfxBin, data, count, in)
}

// Samples makes a .sid file from samples (digi.Bank.Encode); each clip is a song.
func Samples(data []byte, count int, in Info) (*psid.File, error) {
	f, err := image(digiBin, data, count, in)
	if err != nil {
		return nil, err
	}
	f.Real, f.Play = true, 0
	return f, nil
}

// PRG makes a program from a .sid file made by this package: LOAD it, RUN, and it plays a song.
func PRG(f *psid.File, song int) ([]byte, error) {
	if f.Load != base {
		return nil, errors.New("player: this .sid file cannot be made into a program")
	}
	lo, hi := func(v uint16) byte { return byte(v) }, func(v uint16) byte { return byte(v >> 8) }
	p := []byte{0x0B, 0x08, 0x0A, 0x00, 0x9E, '2', '0', '6', '1', 0, 0, 0, // 10 SYS 2061
		0x78, 0xA9, byte(song), 0x20, lo(f.Init), hi(f.Init)} // sei; lda #song; jsr init
	loop := uint16(0x0801 + len(p))
	if f.Real {
		p = append(p, 0x4C, lo(loop), hi(loop))
	} else {
		p = append(p, 0xAD, 0x12, 0xD0, 0xC9, 0x80, 0xD0, 0xF9, // wait for raster line $80
			0x20, lo(f.Play), hi(f.Play), // jsr play
			0xAD, 0x12, 0xD0, 0xC9, 0x80, 0xF0, 0xF9, // wait until it is over
			0x4C, lo(loop), hi(loop))
	}
	out := make([]byte, 2+base-0x0801, 2+base-0x0801+len(f.Data))
	out[0], out[1] = 0x01, 0x08
	copy(out[2:], p)
	return append(out, f.Data...), nil
}
