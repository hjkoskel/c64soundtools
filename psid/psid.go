// Package psid reads and writes .sid files.
package psid

import (
	"encoding/binary"
	"errors"

	"github.com/hjkoskel/c64soundtools/sid"
)

// File is a .sid file.
type File struct {
	Title, Author, Released string
	Load, Init, Play        uint16
	Songs, Start            int    // Start counts from 1
	Speed                   uint32 // bit n: song n is timed by CIA timer A, not by the screen
	Real                    bool   // RSID: a program that sets up its own interrupts
	Systems                 []sid.System
	Chips                   []sid.Chip
	Data                    []byte
}

// Parse reads a .sid file.
func Parse(d []byte) (*File, error) {
	if len(d) < 0x76 || string(d[1:4]) != "SID" || d[0] != 'P' && d[0] != 'R' {
		return nil, errors.New("psid: not a SID file")
	}
	be := binary.BigEndian
	f := &File{Real: d[0] == 'R', Load: be.Uint16(d[8:]), Init: be.Uint16(d[10:]), Play: be.Uint16(d[12:]),
		Songs: int(be.Uint16(d[14:])), Start: int(be.Uint16(d[16:])), Speed: be.Uint32(d[18:]),
		Title: text(d[0x16:0x36]), Author: text(d[0x36:0x56]), Released: text(d[0x56:0x76])}
	at := int(be.Uint16(d[6:]))
	if at > len(d) {
		return nil, errors.New("psid: the file is cut short")
	}
	if be.Uint16(d[4:]) >= 2 && len(d) >= 0x78 {
		fl := be.Uint16(d[0x76:])
		if fl>>2&1 != 0 {
			f.Systems = append(f.Systems, sid.PAL)
		}
		if fl>>3&1 != 0 {
			f.Systems = append(f.Systems, sid.NTSC)
		}
		if fl>>4&1 != 0 {
			f.Chips = append(f.Chips, sid.MOS6581)
		}
		if fl>>5&1 != 0 {
			f.Chips = append(f.Chips, sid.MOS8580)
		}
	}
	f.Data = d[at:]
	if f.Load == 0 {
		if len(f.Data) < 2 {
			return nil, errors.New("psid: the file is cut short")
		}
		f.Load = binary.LittleEndian.Uint16(f.Data)
		f.Data = f.Data[2:]
	}
	if f.Init == 0 {
		f.Init = f.Load
	}
	f.Data = f.Data[:min(len(f.Data), 65536-int(f.Load))]
	return f, nil
}

func text(b []byte) string {
	r := []rune{}
	for _, c := range b { // Latin-1
		if c == 0 {
			break
		}
		r = append(r, rune(c))
	}
	return string(r)
}

func latin1(s string) []byte {
	var b []byte
	for _, r := range s {
		if r > 255 {
			r = '?'
		}
		b = append(b, byte(r))
	}
	return b[:min(len(b), 32)]
}

// TimerSpeed tells whether a song (0 is the first) is timed by the CIA timer, normally 60 times a second.
func (f *File) TimerSpeed(song int) bool { return f.Speed>>min(song, 31)&1 != 0 }

// Bytes is the file in its stored form.
func (f *File) Bytes() []byte {
	h := make([]byte, 0x7C)
	be := binary.BigEndian
	copy(h, "PSID")
	if f.Real {
		h[0] = 'R'
	}
	be.PutUint16(h[4:], 2)
	be.PutUint16(h[6:], 0x7C)
	be.PutUint16(h[10:], f.Init)
	if !f.Real {
		be.PutUint16(h[12:], f.Play)
	}
	be.PutUint16(h[14:], uint16(max(f.Songs, 1)))
	be.PutUint16(h[16:], uint16(max(f.Start, 1)))
	be.PutUint32(h[18:], f.Speed)
	copy(h[0x16:], latin1(f.Title))
	copy(h[0x36:], latin1(f.Author))
	copy(h[0x56:], latin1(f.Released))
	fl := uint16(0)
	for _, s := range f.Systems {
		fl |= 1 << (2 + s)
	}
	for _, c := range f.Chips {
		fl |= 1 << (4 + c)
	}
	be.PutUint16(h[0x76:], fl)
	h = append(h, byte(f.Load), byte(f.Load>>8))
	return append(h, f.Data...)
}
