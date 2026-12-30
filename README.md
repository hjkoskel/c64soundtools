# c64soundtools

Converts modern music and sounds into small data that a Commodore 64 program can play, and includes the 6502 players for it.

| From | To |
|---|---|
| MOD, S3M, MIDI | music for the three SID voices |
| MP3, Ogg, WAV, FLAC with music | the same, with notes found by a small neural network; expect to correct them |
| MP3, Ogg, WAV, FLAC with one sound | a SID sound effect of about 12-22 bytes, or 4-bit samples |

It is a Go library, with a web page and a command line program, `c64snd`, made with it. Nothing else is needed to convert.

## Web page

`index.html` converts one file at a time in the browser: open a sound, choose the part to use, listen to the result and download it. The
.zip has the data, the players and a small `main.c` that is ready to compile. Files are not sent anywhere. With the same settings the results
are the same as from the command line.

For music there is a table of the tracks, or of a module's instruments, or of the melody, bass and chords in a recording. It shows what the
converter makes of each: role, sound, tuning and voice. Change what you like; the other rows follow, and white fields are your own. The rest
of the settings are under "Advanced". Every file starts with settings of its own: a song that loops by itself is set to loop, and a MIDI file that
someone played gets one steady tempo. The command line does neither unless you ask with `-loop` and `-steady`.

What only project files have: instruments and effects of your own, and several files in one program.

| Conversion | Time in the browser |
|---|---|
| Samples, modules, MIDI | up to a few seconds |
| Sound effect | 5 to 35 seconds; you can stop earlier and use the best so far |
| Recording to music | about as long as the recording lasts |

The page works as it is on GitHub Pages, published from the root of the repository. To try it on your own computer, run
`python3 -m http.server` here and open http://localhost:8000. Browsers do not run it straight from the disk.

After a change in the Go code, run `web/build.sh` and commit what it writes in `web/`.

## Command line

```
go install ./cmd/c64snd          # or: go run ./cmd/c64snd ...

c64snd inspect song.s3m                          what is in it
c64snd music   song.s3m -loop -o song.sid        listen in any SID player
c64snd music   song.mid -o song.s -o song.prg    data for ca65, and a program for the C64
c64snd sfx     boom.wav -o boom.toml -o test.wav a SID effect close to a recording
c64snd digi    *.wav -budget 29000 -o voices.s   samples; finds the best codec and rate that fit
c64snd transcribe song.mp3 -o song.mid           notes to correct in a MIDI editor
```

To use only a part of a recording, give `music`, `sfx`, `digi` or `transcribe` a start, an end or both. Both count from the beginning of the
file and need a unit, as in Go: `1400ms`, `2.5s`, `1m10s`.

```
c64snd digi speech.mp3 -start 1400ms -end 3s -o hello.s
```

`digi` with several files takes the same part of each. An effect uses at most 1.5 seconds after the start, or up to 10 if you give an end.

For a whole game, let it write a project file, change that, and build:

```
c64snd init title.mod hello.wav -effect boom.wav writes c64snd.toml
c64snd build                                     writes sound.s and sound.h, and checks the result
```

Recordings become samples, or music if they are longer than 20 seconds; `-effect` makes a SID effect of one. The project file has the
other settings as comments. Times are written the same way there, so one recording can hold many sounds:

```toml
[[samples.clip]]
name  = "hello"
file  = "speech.mp3"
start = "1400ms"
end   = "3s"
```

Output for 64tass, ACME and KickAssembler: `-o x.asm -asm acme`, or `assembler = "acme"` in the project.

## In a cc65 program

`c64snd player -o src` writes the players. `snd.s` plays music and effects, `digi.s` samples.

```c
#include "snd.h"
#include "sound.h"

snd_init();
mus_bank(snd_music);  sfx_bank(snd_effects);  digi_bank(snd_samples);
mus_play(TUNE_TITLE);
/* once per frame: */  snd_frame();
/* any time:       */  sfx_play(SFX_BOOM);  digi_play(CLIP_HELLO);
```

```
cl65 -t c64 --asm-define SND_DIGI=1 -o game.prg main.c sound.s src/snd.s src/digi.s
```

Leave out `digi.s` and the define if you have no samples. Music and effects take 2147 bytes of code and 354 of variables, samples 849 more.
`snd_frame` took at most 2368 cycles in the tests, 38 raster lines. The players use no zero page. Music rests while a sample plays.

### When memory is short

The music player can be built without the parts that your tunes do not use. `c64snd build` prints which ones those are, and the top of
`music.s` explains them. All of them are switches for ca65, for example `--asm-define MUS_DRUMS=0`.

| Music player | Code | Variables |
|---|---|---|
| whole | 1694 | 319 |
| PAL only, frequencies calculated: `SND_NTSC=0 MUS_TABLE=0 MUS_HELD=0` | 1563 | 124 |
| the same without repeats, tempo changes and drums: `MUS_PARTS=0 MUS_TEMPO=0 MUS_DRUMS=0` | 1214 | 96 |
| nothing but notes | 901 | 63 |

`SFX_FIXED=1` replaces `sfx_play` with `sfx_on`, for assembler: effect in A, voice (0 to 2) in X. Use it when each kind of effect has its own voice.
To put the player into segments of your own, define `SND_SEGMENTS`, `SND_CODE`, `SND_RODATA` and `SND_BSS` before including `snd.s`.

These settings of a project help, too:

```toml
[output]
name = "menu"          # writes menu.s and menu.h with menu_music, for more than one project in a program
segment = "MENU"       # where ca65 puts the data
no_parts = true        # for a player with MUS_PARTS=0
```

A MIDI file of a performance can have hundreds of tempo changes, and each costs bytes. `steady = true` under `[[tune]]`, or `-steady`,
plays it all at the average tempo.

`c64soundtools.Parts` and `arrange.MakePlan` tell what the converter would do with every track, without converting.

The data formats are in [FORMAT.md](FORMAT.md), for players of your own.

## As a library

```go
sc, _, err := c64soundtools.ReadMusic(data, c64soundtools.ReadOptions{}) // any music file, as bytes
var bank tune.Bank                                                       // tunes share repeated parts
_, report, err := arrange.Into(&bank, sc, arrange.Options{Loop: true})   // three voices
out, _, err := bank.Encode()                                             // for mus_bank
file, err := player.Music(out, player.Info{Title: "Title"})              // file.Bytes() is a .sid file
sound, err := emu.Render(file, 0, sid.MOS6581, sid.PAL, 44100, 60)       // listen: sound.WAV()
```

`example_test.go` has this as a complete program. The library works on bytes in memory: it opens no files, starts no programs and
needs no cgo. `ParseProject` and `Build` do the same as `c64snd build`, with a function of yours that delivers the files.

| Package | Use |
|---|---|
| (root) | recognise and read files, whole projects |
| `module`, `midi`, `pcm`, `notes` | readers: modules, MIDI, recordings, notes in recordings |
| `score` | music with any number of voices, as all readers give it |
| `arrange` | reduces it to three voices and chooses SID sounds |
| `tune`, `sfx`, `digi` | the three data formats: encode and decode |
| `player`, `emit`, `psid` | 6502 players, assembler and C source, `.sid` and `.prg` files |
| `emu`, `sid`, `dsp` | 6502 and SID emulation, tables, signal processing |

`Built.Export` gives a result in any of the output formats, and `Built.Listen` plays it.

**WebAssembly:** the library also runs as `GOOS=js GOARCH=wasm`. `cmd/c64web` is what the web page uses: `session.go` does the work and
`main_js.go` connects it to `web/worker.js`.

## Tests

`go test ./...` needs nothing else. With cc65, 64tass and ffmpeg installed it also tests with those, and with the games that
`spikes/setup.sh` downloads it compares notes found in recordings with the matching MIDI files.
`player/build.sh` assembles the built-in players again after a change in `player/src`; it needs cc65.

## Not done

- XM and IT modules, and MODs with 15 samples
- drums in recordings, and separating singers from the music
- SID filter in instruments and effects
- reading notes from `.sid` files, writing GoatTracker files
- tests on a real C64. Everything so far ran in the built-in emulator and in VICE

## Licences

MIT, see [LICENSE](LICENSE). This includes the 6502 players. The note-finding network in `notes/model` is Spotify's Basic Pitch, Apache-2.0
(its licence text is next to it and must stay there). The Go libraries in use are MIT, BSD, Apache-2.0 or Unlicense; `web/licenses.txt` has
the texts for the web page.
