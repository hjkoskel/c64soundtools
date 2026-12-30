// Package pcm reads recordings (WAV, MP3, Ogg Vorbis, FLAC) into plain mono sound and prepares it
// for conversion. Everything works on bytes in memory, so it also runs in a browser.
package pcm

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/hjkoskel/c64soundtools/dsp"
	"github.com/jfreymuth/oggvorbis"
	"github.com/mewkiz/flac"
	mp3 "github.com/tphakala/go-mp3"
)

// Sound is a mono recording. Full level is 1.
type Sound struct {
	Rate    int
	Samples []float64
}

// Seconds is the length.
func (s Sound) Seconds() float64 {
	if s.Rate == 0 {
		return 0
	}
	return float64(len(s.Samples)) / float64(s.Rate)
}

// Clone is an independent copy.
func (s Sound) Clone() Sound { return Sound{s.Rate, append([]float64(nil), s.Samples...)} }

// Format names the kind of file from its first bytes: "wav", "mp3", "ogg", "flac" or "".
func Format(d []byte) string {
	switch {
	case len(d) >= 12 && string(d[:4]) == "RIFF" && string(d[8:12]) == "WAVE":
		return "wav"
	case bytes.HasPrefix(d, []byte("OggS")):
		return "ogg"
	case bytes.HasPrefix(d, []byte("fLaC")):
		return "flac"
	case bytes.HasPrefix(d, []byte("ID3")), len(d) > 2 && d[0] == 0xFF && d[1]&0xE0 == 0xE0:
		return "mp3"
	}
	return ""
}

// Decode reads a recording in any supported format and mixes it to mono.
func Decode(d []byte) (Sound, error) {
	switch Format(d) {
	case "wav":
		return decodeWAV(d)
	case "ogg":
		return decodeOgg(d)
	case "flac":
		return decodeFLAC(d)
	case "mp3":
		return decodeMP3(d)
	}
	return Sound{}, errors.New("pcm: not a WAV, MP3, Ogg Vorbis or FLAC file")
}

func decodeMP3(d []byte) (Sound, error) {
	dec := mp3.NewDecoder()
	frame := make([]float32, mp3.FrameSize*2)
	s := Sound{}
	for pos := 0; pos < len(d); {
		n, info, err := dec.DecodeFrame(d[pos:], frame)
		if info.FrameBytes == 0 {
			if err != nil && len(s.Samples) == 0 {
				return s, fmt.Errorf("pcm: mp3: %w", err)
			}
			break
		}
		pos += info.FrameBytes
		if n == 0 {
			continue
		}
		s.Rate = info.SampleRate
		for i := range n {
			v := 0.
			for c := range info.Channels {
				v += float64(frame[i*info.Channels+c])
			}
			s.Samples = append(s.Samples, v/float64(info.Channels))
		}
	}
	if len(s.Samples) == 0 {
		return s, errors.New("pcm: mp3: no sound found")
	}
	return s, nil
}

func decodeOgg(d []byte) (Sound, error) {
	x, f, err := oggvorbis.ReadAll(bytes.NewReader(d))
	if err != nil {
		return Sound{}, fmt.Errorf("pcm: ogg: %w", err)
	}
	s := Sound{Rate: f.SampleRate, Samples: make([]float64, len(x)/f.Channels)}
	for i := range s.Samples {
		for c := range f.Channels {
			s.Samples[i] += float64(x[i*f.Channels+c]) / float64(f.Channels)
		}
	}
	return s, nil
}

func decodeFLAC(d []byte) (Sound, error) {
	st, err := flac.New(bytes.NewReader(d))
	if err != nil {
		return Sound{}, fmt.Errorf("pcm: flac: %w", err)
	}
	s := Sound{Rate: int(st.Info.SampleRate)}
	full := math.Ldexp(1, int(st.Info.BitsPerSample)-1)
	for {
		f, err := st.ParseNext()
		if err == io.EOF {
			return s, nil
		}
		if err != nil {
			return Sound{}, fmt.Errorf("pcm: flac: %w", err)
		}
		for i := range int(f.BlockSize) {
			v := 0.
			for _, c := range f.Subframes {
				v += float64(c.Samples[i])
			}
			s.Samples = append(s.Samples, v/full/float64(len(f.Subframes)))
		}
	}
}

func decodeWAV(d []byte) (Sound, error) {
	le := binary.LittleEndian
	var format, ch, bits int
	s := Sound{}
	for p := 12; p+8 <= len(d); {
		id, n := string(d[p:p+4]), int(le.Uint32(d[p+4:]))
		b := d[p+8:]
		b = b[:min(max(n, 0), len(b))] // tolerate a wrong length
		switch id {
		case "fmt ":
			if len(b) < 16 {
				return s, errors.New("pcm: wav: short format chunk")
			}
			format, ch, s.Rate, bits = int(le.Uint16(b)), int(le.Uint16(b[2:])), int(le.Uint32(b[4:])), int(le.Uint16(b[14:]))
			if format == 0xFFFE && len(b) >= 26 {
				format = int(le.Uint16(b[24:]))
			}
		case "data":
			if ch == 0 || s.Rate <= 0 {
				return s, errors.New("pcm: wav: no usable format chunk before the data")
			}
			var get func([]byte) float64
			switch {
			case format == 1 && bits == 8:
				get = func(b []byte) float64 { return (float64(b[0]) - 128) / 128 }
			case format == 1 && bits == 16:
				get = func(b []byte) float64 { return float64(int16(le.Uint16(b))) / 32768 }
			case format == 1 && bits == 24:
				get = func(b []byte) float64 {
					return float64(int32(b[0])<<8|int32(b[1])<<16|int32(b[2])<<24) / (1 << 31)
				}
			case format == 1 && bits == 32:
				get = func(b []byte) float64 { return float64(int32(le.Uint32(b))) / (1 << 31) }
			case format == 3 && bits == 32:
				get = func(b []byte) float64 { return float64(math.Float32frombits(le.Uint32(b))) }
			case format == 3 && bits == 64:
				get = func(b []byte) float64 { return math.Float64frombits(le.Uint64(b)) }
			default:
				return s, fmt.Errorf("pcm: wav: format %d with %d bits is not supported", format, bits)
			}
			w := bits / 8
			s.Samples = make([]float64, len(b)/(w*ch))
			for i := range s.Samples {
				for c := range ch {
					s.Samples[i] += get(b[(i*ch+c)*w:]) / float64(ch)
				}
			}
			return s, nil
		}
		p += 8 + n + n&1
		if n < 0 {
			break
		}
	}
	return s, errors.New("pcm: wav: no data")
}

// WAV is the sound as a 16-bit WAV file. Louder parts than full level are clipped.
func (s Sound) WAV() []byte {
	b := make([]byte, 44+2*len(s.Samples))
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 1)
	le.PutUint32(b[24:], uint32(s.Rate))
	le.PutUint32(b[28:], uint32(2*s.Rate))
	le.PutUint16(b[32:], 2)
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(2*len(s.Samples)))
	for i, v := range s.Samples {
		le.PutUint16(b[44+2*i:], uint16(int16(math.Round(min(max(v, -1), 1)*32767))))
	}
	return b
}

// Resample is the sound at another rate.
func (s Sound) Resample(rate int) Sound {
	return Sound{rate, dsp.Resample(s.Samples, s.Rate, rate, .45)}
}

// Trim cuts silence from both ends: everything quieter than level times the loudest sample.
// Pauses inside the sound stay.
func (s Sound) Trim(level float64) Sound {
	peak := 0.
	for _, v := range s.Samples {
		peak = max(peak, math.Abs(v))
	}
	a, b := 0, len(s.Samples)
	for a < b && math.Abs(s.Samples[a]) <= level*peak {
		a++
	}
	for b > a && math.Abs(s.Samples[b-1]) <= level*peak {
		b--
	}
	return Sound{s.Rate, s.Samples[a:b]}
}
