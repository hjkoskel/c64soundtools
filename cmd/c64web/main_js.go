//go:build js

package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"

	snd "github.com/hjkoskel/c64soundtools"
	"github.com/hjkoskel/c64soundtools/emit"
	"github.com/hjkoskel/c64soundtools/pcm"
)

// The worker calls c64call(id, function, settings as JSON, bytes or null) and gets the answer by
// c64reply(id, error or null, result as JSON, bytes or null). Meanwhile there is c64progress(0..1),
// and c64stop() ends the search for a sound effect early.
func main() {
	var (
		s    session
		one  sync.Mutex
		stop atomic.Bool
	)
	js.Global().Set("c64stop", js.FuncOf(func(js.Value, []js.Value) any { stop.Store(true); return nil }))
	js.Global().Set("c64call", js.FuncOf(func(_ js.Value, a []js.Value) any {
		id, name, settings := a[0], a[1].String(), []byte(a[2].String())
		var in []byte
		if !a[3].IsNull() {
			in = make([]byte, a[3].Length())
			js.CopyBytesToGo(in, a[3])
		}
		go func() {
			one.Lock()
			defer one.Unlock()
			stop.Store(false)
			out, bytes, err := call(&s, name, settings, in, func(d float64) bool { return report(d, &stop) })
			text, data, fail := js.Null(), js.Null(), js.Null()
			if err != nil {
				fail = js.ValueOf(err.Error())
			}
			if out != nil && err == nil {
				j, _ := json.Marshal(out)
				text = js.ValueOf(string(j))
			}
			if bytes != nil && err == nil {
				data = js.Global().Get("Uint8Array").New(len(bytes))
				js.CopyBytesToJS(data, bytes)
			}
			js.Global().Call("c64reply", id, fail, text, data)
		}()
		return nil
	}))
	select {}
}

var last time.Time

// report passes the progress on. Now and then it waits a moment, which lets the worker see that
// someone pressed stop.
func report(d float64, stop *atomic.Bool) bool {
	if time.Since(last) > 100*time.Millisecond {
		js.Global().Call("c64progress", d)
		time.Sleep(time.Millisecond)
		last = time.Now()
	}
	return !stop.Load()
}

func call(s *session, name string, settings, in []byte, progress func(float64) bool) (out any, bytes []byte, err error) {
	defer func() { // a broken file must not end the program
		if r := recover(); r != nil {
			err = fmt.Errorf("the converter failed, please report this: %v", r)
		}
	}()
	var x struct {
		Name      string       `json:"name"`
		Ext       string       `json:"ext"`
		Assembler emit.Dialect `json:"assembler"`
		Chip      string       `json:"chip"`
		System    string       `json:"system"`
	}
	if name == "convert" || name == "plan" {
		var o options
		if err := json.Unmarshal(settings, &o); err != nil {
			return nil, nil, err
		}
		if name == "plan" {
			p, err := s.plan(o)
			return p, nil, err
		}
		r, err := s.convert(o, progress)
		return r, nil, err
	}
	if err := json.Unmarshal(settings, &x); err != nil {
		return nil, nil, err
	}
	f := snd.Form{Assembler: x.Assembler}
	f.Chip, f.System = machine(x.Chip, x.System)
	switch name {
	case "open":
		o, err := s.open(x.Name, in)
		return o, floats(s.sound), err
	case "listen":
		p, err := s.listen(f)
		return map[string]int{"rate": p.Rate}, floats(p), err
	case "export":
		d, err := s.export(x.Ext, f)
		return nil, d, err
	}
	return nil, nil, fmt.Errorf("there is no function %q", name)
}

// floats are the samples as the bytes of a Float32Array.
func floats(s pcm.Sound) []byte {
	b := make([]byte, 0, 4*len(s.Samples))
	for _, v := range s.Samples {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(v)))
	}
	return b
}
