# C64 sound tools: plan

One Go program that turns modern sound files (MP3, Ogg, WAV, FLAC, MIDI, MOD, S3M, XM, IT) into data a
Commodore 64 program can play with a few calls, plus the small 6502 players for that data.

Working name: `c64snd`. Written 2026-12-30.

**Status (2026-12-30): milestones 0 to 6 are built** as a Go library with the program `c64snd` on top, except for the tests on real machines and the
listening tests. Section 12 has the results, `README.md` tells how to use it, `FORMAT.md` describes the data.

**Contents:** 1 Goal · 2 What your ports already do · 3 Methods used elsewhere · 4 Measured: digi level ·
5 Design · 6 Command line · 7 Output formats · 8 Conversion methods · 9 C64 players · 10 Checking ·
11 Go libraries · 12 Milestones · 13 Risks · 14 Decisions · 15 Sources

---

## 1. Goal

Every C64 port on github.com/hjkoskel has its own one-off converter, mostly Python, with the song's
settings written into the code. They solve the same problems again each time. This tool replaces them.

Two kinds of output:

| Kind | What it is | Good for | Typical size |
|---|---|---|---|
| **Tracker** (notes, instruments, register changes) | the SID plays it itself | music, most sound effects | 8-30 bytes per second |
| **Wave** (digi, sample playback) | the CPU feeds samples to the SID | speech, voices, special effects | 1300-4000 bytes per second |

The size gap decides most things: 40 KB holds about 10-30 seconds of digi, or a whole game's music. So **an
MP3 song has to become notes**, and only short clips stay as waves.

**Not in scope:** a tracker editor (GoatTracker and SID-Wizard exist), and converting whole songs to digi
streamed from disk.

---

## 2. What your ports already do

### 2.1 Music

| Repo | Input | How it gets down to 3 voices | Result |
|---|---|---|---|
| melee64 `mod2sid.py` | MOD, 4 ch | Ditties: a note takes a free voice, else cuts the oldest. Battle music: fixed channel → voice, repeated patterns stored once | 107.5 s in 845 bytes; 25 ditties in 1961 bytes |
| kops64 `s3m2sid.py` | S3M, 10 ch | Lead by instrument priority (another line takes over after 8 quiet rows), lowest bass note, 2-bit drums | 472 bytes |
| seadrone `convert_midi.py` | MIDI, 10 tracks + drums | Highest note of the lead tracks, trombone as harmony, lowest tuba note; drums interrupt the bass | 108 s in about 3 KB |
| loomplayer `sidconv` (**Go**) | AdLib, up to 9 voices | Melody, bass, everything else as an arpeggio on voice 3; writes a PSID | 41 KB for all music and effects |
| stuka `mktunes.py` | MIDI + text | Picked channels; chords as a 2-note arpeggio; one byte per event (note index, length index) | 3 tunes |
| skortsi64 `gen_music.py` | ACME source | Already 3 voices; repacked to one byte per event | half of the two-byte format |
| skyway `musicgen` (**Go**) | song text in the source | Written for 3 voices: lead, bass pattern, chord arpeggio + snare | step arrays |
| choppingmall `gen_jingles.py` | transcribed by hand from JavaScript | Lead, bass, arpeggio | 3-byte events |
| inva64 `mkmusic.py` | GoatTracker PSID | None: cuts player and song out of the .sid | at most 1466 bytes |

### 2.2 Digis

| Repo | Format | Rate | Playback |
|---|---|---|---|
| puukko | 4-bit, 2 per byte | 6000 Hz | NMI |
| villapaitapeli | 4-bit, 2 per byte | 5000 Hz | NMI, 29 KB for 6 clips |
| melee64 | 4-bit, 2 per byte | 2500-4000 Hz | NMI, 57 + 37 cycles per byte (about 16 % CPU at 3.5 kHz) |
| inva64 | vector quantized, 5 samples per byte | 6594 Hz | polled timer, screen and game stop; 36.7 s in 49 KB |

### 2.3 Sound effects

- **By hand:** kops64, stuka, slide64, spurgu64, skyway, puukko. Small tables of waveform, ADSR, start pitch,
  sweep and length.
- **Computed from synth parameters:** skortsi64 `gen_sfx.py` (27 effects from C source: sweep, vibrato, filter).
- **Captured frame by frame:** loomplayer (OPL state 50 times a second, stored as register changes).
- **From a WAV automatically:** nobody yet. stuka's `sfxcheck.py` compares the result with the original WAV
  (length, loudness, brightness), which is the measuring half of that job.

### 2.4 What to carry over

1. **Melody + bass + arpeggio is the best general reduction**; drums borrow a voice for a few frames.
2. **Every song needs a few manual choices** (which track leads, which instrument is a snare). These belong in
   a settings file per song, not in the converter's code.
3. **Sample tuning lies.** kops64 found every tonal sample about 5.7 semitones above its written note. Measure the
   real pitch of each sample.
4. **Effects and music share voices.** Players need "this voice is taken" (melee64 `mus_hold`), with the least
   important voice taken first (loomplayer: chords, bass, melody).
5. **Round positions, not lengths**, when converting time to frames, or voices drift apart (puukko).
6. **Checking by listening to VICE's output works** (stuka `tunecheck.py`: is each note louder than its
   semitone neighbours?).

### 2.5 What the shared tool should fix

- Four different resamplers. puukko's (box filter + linear interpolation) lets aliasing through.
- Digi level setup differs between repos, and none is the loudest on both SID chips (section 4).
- No repo converts recorded music to notes. The material was always MIDI, a module, or transcribed by hand.

---

## 3. Methods used elsewhere

### 3.1 Notes

- **Import into a tracker, finish by hand.** GoatTracker's `MOD2SNG` drops one of the four channels, converts
  patterns and leaves instruments to you [1]. SID-Wizard also converts MIDI and XM [2].
- **Shared intermediate form.** ChiptuneSAK (Python) imports MIDI, SID and GoatTracker into one representation,
  edits that, and exports; its authors also started from a pile of one-off tools [3]. Section 5 copies this idea.
- **Arpeggio** instead of chords: one note per frame. **Drums** as short waveform/pitch programs.
- **Hard restart:** gate off and ADSR cleared 2 frames before a note, because the SID's envelope can otherwise start
  late (the "ADSR bug") [4]. Several of your players release 1 frame or 1 tick early instead, so this is a possible improvement.
- **Recording → notes:** WAV2SID65 separates a song into vocals, bass, drums and the rest with a neural network
  (Demucs), finds pitches (YIN for single lines, FFT for chords) and writes MIDI. It has no SID export yet [5].

### 3.2 Playing samples

| Method | Quality | Cost | 6581 / 8580 |
|---|---|---|---|
| **4-bit through `$D418`** | 16 levels | 1 write per sample; timing jitter hardly matters | both, 8580 needs held voices (section 4) |
| 3-bit samples + 8 in `$D418`, with music playing | 8 levels, less distortion of the music [6] | same | mainly 6581 |
| Pulse width modulation | more bits, loud carrier tone [6] | nearly all CPU | both |
| Waveform seeking (SounDemoN, 2008) | 8-bit data; 5-6 bits in practice at 16 kHz [7][8] | 1-2 voices, 4 writes per sample, stable timing | both, poor in emulators that lack the waveform-0 effect [7] |
| **Mahoney's `$D418` table** (2014) | 8-bit data, up to 44.8 kHz [8] | 1 write per sample, all 3 voices + filter; 256-byte table per chip type | both; emulators managed only about 5 bits in 2014 [8] |

### 3.3 Compressing samples

Tested on inva64's 24 speech clips (36.7 s) with inva64's own filters. STOI estimates how understandable speech is, from
0 to 1. SNR is misleading here: it favours low sample rates, which sound dull.

| Codec | Rate | Bytes per second | SNR | STOI |
|---|---|---|---|---|
| **VQ, 6 samples per byte** | 7900 Hz | 1359 | 13.0 dB | **0.768** |
| **VQ, 5 samples per byte** (inva64 today) | 6594 Hz | 1354 | 14.1 dB | **0.762** |
| 2-bit steps | 4690 Hz | 1322 | 14.3 dB | 0.712 |
| 1-bit steps | 8450 Hz | 1322 | 10.3 dB | 0.695 |
| 4-bit PCM | 2640 Hz | 1320 | 21.1 dB | 0.693 |
| **VQ, 4 samples per byte** | 8000 Hz | 2029 | 15.4 dB | **0.826** |
| 2-bit steps | 7110 Hz | 2003 | 15.4 dB | 0.801 |
| 4-bit PCM | 4000 Hz | 2000 | 20.9 dB | 0.754 |
| 4-bit PCM | 6000 Hz | 3000 | 20.6 dB | 0.839 |
| 2-bit steps | 10660 Hz | 3001 | 15.5 dB | 0.867 |

- **VQ wins at equal size.** It needs about a third less memory than 4-bit PCM for the same clarity. VQ sizes include the codebook.
- **2-bit steps suit a few short clips**, because they need no codebook. For one 1.3 s clip they matched VQ with 2637 bytes against 3014.
- Noise shaping of 4-bit PCM gave nothing at 6 kHz and very little at 8 kHz (0.904 against 0.895).
- "Steps" is my simplified version of SSDPCM [9][10][15]: 32 samples in 9 bytes, one byte with two step sizes and then 2-bit codes,
  all in the 16 levels of `$D418`. The best codes are found exactly, by dynamic programming. The original with finer levels was not tested.

### 3.4 Speech from the SID's own voices

Radwar's *Formant* sets three voices to the three formant frequencies, with sustain as loudness, triangle for
voiced and noise for hissing sounds [11]. That costs far less than digi and sounds robotic. WAV2VGM does the
general version for the OPL3 (strongest spectrum peaks per frame) [12]. With only 3 voices this is an experiment.

---

## 4. Measured: how to hold the voices for `$D418` digis

The volume register can only scale a level that is there. The 6581 has one by itself, the 8580 almost none, so
players hold voices at a constant level. Your repos disagree on how: puukko, inva64 and villapaitapeli hold all three
high; melee64 holds one, high on a 6581 and low on an 8580.

I measured it: `$D418` switched between 0 and 15 at 468 Hz, recorded from VICE 3.10 (reSID). Loudness (RMS):

| Voices held | 6581 | 8580 |
|---|---|---|
| none | 4753 | 737 |
| 1 high | 8476 | **650** (quieter than none) |
| 3 high (`$49`: pulse + test + gate) | **15113** | 3579 |
| 1 low | 3810 | 2869 |
| 2 low | 2880 | 4912 |
| 3 low (`$41`, pulse width `$FFF`, frequency 0) | 1949 | **6881** |

- **Default:** detect the chip, then hold all three voices **high on a 6581, low on an 8580**. On an 8580 that is
  5.7 dB louder than what puukko, inva64 and villapaitapeli do now.
- **If only one voice is free:** the same rule, as melee64 does.
- **No detection possible:** all three high is the only setup that works reasonably on both.
- Detection: start a sawtooth on voice 3 and read `$D41B` (6581 gives 3, 8580 gives 2), not on a badline [13].

This is emulation only. **Real 6581 and 8580 machines still have to confirm it** (milestone 1).

---

## 5. Design

```
 readers                 middle (Go structs, can be saved as text)      writers
 ───────                 ─────────────────────────────────────────      ───────
 .mid ──────────────┐
 .mod .s3m .xm .it ─┼──► Score: notes, instruments, tempo ──reduce──►  Tune   ──► tune stream, .sid, .sng, .mid
 song text ─────────┤        ▲
                    │        │ transcribe
 .mp3 .ogg .wav ────┴──► PCM ┼──────────────────fit────────────────►  Effect ──► segments or register frames
 .flac                       └──────────────────encode─────────────►  Digi   ──► pcm4, vq, step2, ...
 .sid ──► 6502 emulator ──► register frames ──────────────────────►  Effect / Tune
```

Rules:

1. **Every reader produces `Score` or `PCM`.** Every writer consumes `Tune`, `Effect` or `Digi`. A new input or
   output never touches the other side.
2. **`Score` keeps everything** (all channels, volumes, sample names). Reduction to 3 voices is a separate step, so the
   settings can change without re-reading, and the reduced result can be saved as MIDI and corrected.
3. **Same input + same settings = same bytes.** Generated files can be committed and diffed.
4. **No external programs needed to convert.** Assembler, VICE, ffmpeg and Demucs are optional extras. The small note-finding model
   of 8.4 is built in.

Go packages, as built. The library works on bytes in memory, without files, other programs or cgo, so that other software and the
web page (WebAssembly) can use it. Only `cmd/c64snd` touches files.

| Package | Content |
|---|---|
| (root) | recognises and reads any file; whole projects (`c64snd.toml`) |
| `score` | notes, instruments, tempo map |
| `midi`, `module`, `pcm`, `psid` | readers, and writers for MIDI, WAV, `.sid` |
| `notes` | recording → notes, runs the model of 8.4 in plain Go |
| `arrange` | the reduction strategies of 8.1, SID sounds and drums |
| `tune`, `sfx`, `digi` | the data formats, each with encoder and decoder |
| `player` | the 6502 sources, and assembled copies inside the library |
| `emit` | ca65, 64tass, ACME, KickAssembler, C header |
| `emu` | 6502, SID, timers and the cycles the screen takes |
| `sid`, `dsp` | tables; resampler, filters, compressor, pitch |
| `cmd/c64snd`, `cmd/c64web` | the command line program; the converter behind the web page |

**Web page, as built:** `index.html` in the root, for GitHub Pages, and plain CSS and JavaScript in `web/`. The converter is 2.3 MB to download and runs
in a worker, so the page does not stop. It has one thread: an effect takes 5 to 35 s, notes in a recording about as long as the recording.
The page makes one tune, effect or clip at a time. Whole projects (`c64snd.toml`) are only for the command line.

---

## 6. Command line

```
c64snd inspect song.s3m                          channels, instruments with measured pitch, polyphony
c64snd music song.s3m -o tune.s -o tune.sid      convert; the ending chooses the output
c64snd digi *.wav -budget 29000 -o voices.s      choose codec and the highest rate that fits
c64snd sfx boom.wav -o boom.s                    fit a SID effect to a recording
c64snd digi speech.mp3 -start 1400ms -end 3s -o hello.s    only a part of a recording; also music, sfx, transcribe
c64snd transcribe song.mp3 -o song.mid
c64snd render tune.sid -o out.wav                listen on the PC (-sid 6581|8580)
c64snd init title.mod hello.wav -effect boom.wav write c64snd.toml with automatic choices, to be edited
c64snd build                                     everything in c64snd.toml, in one go, and check it (section 10)
c64snd check                                     the same without writing files
c64snd player -o src                             the 6502 players
```

`init` then `build` is the important pair: automatic first try, then edit the file. For example:

```toml
[[tune]]
name   = "menu"
file   = "tense.s3m"
last   = 5                 # play positions 0 to 4
loop   = true
reduce = "melody-bass-drums"
voices = 2                 # leaves one free for effects

[tune.instrument.19]
role = "lead"
sound = "reed"
transpose = 6              # measured: the sample sounds 5.7 semitones high

[tune.instrument.7]
drum = "kick"

[[effect]]
name = "boom"
file = "boom.wav"

[samples]
budget = 29000
[[samples.clip]]
file = "hello.wav"
```

---

## 7. Output formats

All data is position independent (offsets from the start of the data) and documented in `FORMAT.md`.

### 7.1 Tune stream

One byte stream per voice. The commands are those of melee64 plus new ones. The header and the instruments differ, so melee64's
existing data has to be converted again:

| Byte | Meaning |
|---|---|
| `$00-$5F` | note, C-0 upwards; then wait the current duration |
| `$60` / `$61` | gate off / keep sounding, then wait |
| `$62` | end of voice |
| `$63 lo hi` / `$64 lo hi` / `$65` | jump / call part / return |
| `$66 lo hi n` | *new:* call part, transposed by `n` until it returns |
| `$67 n` | *new:* drum program `n`, then the voice's note comes back |
| `$68` + 4 bytes | *new:* tempo, PAL and NTSC |
| `$69` | *new:* the next note changes only the pitch |
| `$80-$BF` | duration 1-64 ticks, stays in force |
| `$C0-$DF` | instrument 0-31 |
| `$E0-$FF` | *new:* arpeggio 0-31 (`$E0` = off) |

**Time is in ticks, not frames.** The player adds a tempo step to an accumulator every frame (seadrone and kops64
do this). One set of data then plays at the right speed on PAL and NTSC, and follows tempo changes. A step of exactly 1.0
gives melee64's behaviour.

**Repeats are found automatically**, also transposed ones and across voices: take the repeat that saves most bytes, make it a
part, and search again until nothing gets smaller. This took under a second in total for these tunes, and every result expanded back to the original:

| Tune | Without parts | Exact repeats | With transposed repeats | Your converter today |
|---|---|---|---|---|
| melee64 `battle.mod` | 2697 | 732 | **635** | 845 |
| melee64, 25 ditties | 1964 | 1874 | **1839** | 1961 |
| seadrone, 3 voices without drums | 2376 | 2102 | **1995** | 2448 |

An instrument is 8 bytes: waveform, AD, SR, pulse width, pulse sweep, vibrato, and waveform and pitch of the first frame.

### 7.2 Effects

Built: **segments** (skortsi64) of 10 bytes: waveform, ADSR, start pitch, sweep, pulse width, length with and without gate.

Not built: **register frames** (loomplayer), a mask byte per frame and then only the changed registers. Segments were close enough for all 15 test effects.

### 7.3 Digis

A header (codec, timer value for PAL and NTSC, length) and the data. Codecs: `pcm4` first, then `vq` and `step2`
(section 3.3); `mahoney8` is not built. The tool tries them all and picks the clearest that fits. `-budget` works like inva64's `mksamples.py`: it finds the highest rate that fits.

---

## 8. Conversion methods

Good algorithms exist for most of the job. Tested on your own files, except where noted:

| Job | Use | Result |
|---|---|---|
| Recording → notes | **Basic Pitch**, a small neural network [14] | clearly better than classic signal processing; runs in plain Go |
| One voice or instrument → notes | **SwiftF0** [16] | high in a published comparison [17], small, and free to use; not tested by me on single voices |
| Many channels → 3 voices | the rules of 8.1 | found nothing published that is clearly better |
| Recording → SID effect | **evolutionary search** with a SID emulator | closer to the WAV than the hand-made effect in 15 of 15 |
| Samples → few bytes | **VQ**; 2-bit steps for a few short clips | section 3.3 |
| Notes → few bytes | **search for repeats, also transposed** | battle music 25 % smaller, section 7.1 |

### 8.1 Many channels → 3 voices

| Strategy | Use | From |
|---|---|---|
| `melody-bass-arp` (**default**) | orchestral MIDI, dense music | loomplayer |
| `melody-bass-drums` | modules with a strong beat | kops64 |
| `melody-bass-harmony` + drum interrupts | hymns, marches, film music | seadrone |
| `fixed` | 4-channel MODs where you know which channel matters | melee64 battle music |
| `dynamic` | short jingles with few overlaps | melee64 ditties |

Research offers little for this step. LakhNES turned 175,000 MIDI files into NES music by giving single-note instruments to the voices
*at random* [18], as training data. So simple rules plus your settings per song remain the best choice.

All of them accept a list of priorities and a voice limit. `inspect` reports how many notes each strategy would drop.

### 8.2 Modules

- Play the module tick by tick and record each channel's real pitch and volume. Slides, vibrato and arpeggio effects then
  come out right without a rule for each effect. Steady notes go to the tune stream; only moving ones need extra data.
- Note end: next note, volume 0, or the end of a sample that does not loop.
- Per sample: measured pitch, tonal or noisy, brightness, length. That suggests a role and a SID instrument; the sample's name
  is a second hint.

### 8.3 MIDI

General MIDI program and drum numbers give the first instrument choice. Velocity goes to sustain in a few steps, since
the SID has no volume per voice. Tempo changes are kept as a tempo map.

### 8.4 Recorded music (MP3, Ogg) → notes

The hardest part, but better than expected. The target needs only melody, bass, chords and drums, not a complete transcription.

Test: three of your recordings that have a matching MIDI file. Share of time with the right note (melody: octave ignored):

| | `germany.ogg` | `kamerad.ogg` | `seasoundtrack.mp3` |
|---|---|---|---|
| **Melody**, Basic Pitch, highest note | 95 % | 87 % | 60 % |
| **Melody**, Basic Pitch, smoothed path | 89 % | 95 % | 48 % |
| Melody, classic harmonic sum | 75 % | 80 % | 40 % |
| **Bass**, Basic Pitch, exact octave | 89 % | - | 95 % |
| Bass, classic harmonic sum, exact octave | 11 % | - | 30 % |
| **Chords**, Basic Pitch (F1, 1 = perfect) | 0.91 | - | 0.84 |
| Chords, classic harmonic sum | 0.87 | - | 0.75 |

- **Bass and chords are usable as they are.** The melody is good in thin arrangements and weak where several instruments play high notes.
- These recordings appear to be MIDI played by a synthesizer: they follow the MIDI file's tempo exactly. **Expect worse from real recordings.**
- The "classic" rows are my own simple version; a carefully tuned one would do better.
- **It fits the tool:** 16,782 trained values in a 230 KB file, Apache-2.0. My plain Go test gave the same output as the reference
  program (difference at most 0.00002) and needs about 8 s for a 111 s song. No Python or extra library is needed.

Steps:

1. Basic Pitch → strength of every note, 86 times a second.
2. **Bass:** lowest clear note. **Chords:** pitch classes per beat → arpeggio. **Melody:** both ways above; `init` writes both and you pick.
3. **Drums:** onsets in three frequency bands → kick, snare, hi-hat. Not tested yet.
4. Clean up as in the one study of pop songs → 8-bit music [19]: keep at most the 3 strongest accompaniment notes, smooth over 9 frames and
   drop single-frame notes. Its 33 listeners found the result close to real 8-bit music, but its pitch accuracy only moderate.
5. Write MIDI or song text **for correction by hand**, then continue as 8.3.

For songs with vocals, that study separates the voice first. Users can do this with Demucs and pass in the separate WAVs; Demucs itself
is too large to build in. A single voice or instrument goes to SwiftF0 (MIT, 135 KB).

### 8.5 Recording → SID effect

1. Start from random settings of waveform, ADSR, start pitch, sweep, length and filter.
2. Render each with `emu`, compare its spectrum over time with the recording, mix the best ones, repeat (differential evolution).
   In a published comparison of ten methods a genetic algorithm did best and differential evolution did well, while gradient
   descent did worse than random search [20].
3. Report length, loudness and brightness next to the original (stuka `sfxcheck.py`), and write a WAV to listen to.

Tested with stuka's 15 effects, in stuka's own table format (7 settings per effect):

| | Hand-made | Fitted |
|---|---|---|
| Average spectrum difference | 11.5 dB | **5.7 dB**, better in 15 of 15 |
| Length, typical error | factor 1.60 | factor **1.05**, closer in 12 of 15 |
| Brightness, typical error | factor 1.21 | factor **1.18**, closer in 10 of 15 |

**As built**, without the filter and with up to two segments: 5.21 dB on average, 12-22 bytes.

Nobody has listened to the results yet. Closer to the WAV is also not always
better in a game: some hand-made effects are probably short on purpose, so the maximum length is a setting.

Limits to respect: a voice reaches 3849 Hz at most (PAL), sustain can only be lowered without restarting the note, and there
is one filter for all voices.

### 8.6 Recording → digi

Mono → trim silence at both ends → high-pass 120 Hz → low-pass at 0.45 × the new rate → resample (windowed sinc) → treble
boost → compress → scale so that the 99.5th percentile is full level → quantize. The compressor matters most with only 16 levels.
Also write a preview WAV with exactly the values the C64 will play.

---

## 9. C64 players

Written in ca65, since nearly all your ports use cc65. Callable from C and assembly:

```c
void snd_init(void);                 /* finds PAL/NTSC and 6581/8580 */
void mus_bank(const void *tunes);    /* likewise sfx_bank, digi_bank */
void mus_play(unsigned char tune);
void sfx_play(unsigned char id);     /* priority; takes the least important voice */
void digi_play(unsigned char id);    /* NMI; holds the voices as in section 4 */
/* snd_frame: call once per frame from your raster interrupt */
```

- Each part is optional at assembly time: music only, effects only, digi only.
- No zero page (self-modified addresses, as melee64 and kops64), so C code and depackers are not disturbed.
- Digi stops cleanly for disk loading.
- `.sid` output uses an assembled player embedded in the Go library, as `sidconv` does. No assembler is needed to produce one.

| Bytes of code and tables | Planned | Built |
|---|---|---|
| Music | 450 | **1694**, or 901 to 1563 with parts left out |
| Effects | 300-500 | 529 |
| Music and effects | | 2147 |
| Samples | 600 | 849 |

The music player is much larger than planned: note tables, arpeggio, vibrato, pulse sweep, drums, transposed parts and tempo for PAL and NTSC
are all in it. melee64's own player does less. A game can leave out the parts its tunes do not use (`README.md`), and `c64snd build` tells which.
`mus_over()`, a jingle over the music, is not built.

**Two faults found by comparing with VICE**, both worth knowing for your existing ports:

1. **Gate before envelope.** Writing a long release just before opening the gate can delay the attack by up to 33 ms or drop a short note.
   The players now open the gate first.
2. **Lost sample interrupts.** With the screen on, the video chip takes about 40 cycles on every eighth line. Above about 5 kHz, timer interrupts got
   lost: clips were about 2 % too long at 8 kHz, and roughly 10 % too long and distorted with `step2` at 6 kHz. The player now counts the samples that are due with timer B.
   The emulator takes those cycles too, so the tests see this.

---

## 10. Checking

`c64snd build` and `check` do the first, fourth and fifth of these. The others are in `go test` or were done by hand.

| Check | How | Needs VICE |
|---|---|---|
| Data is right | decode the output again and compare the events; play it with the real 6502 code and compare every register | no |
| Notes are audible | render; each note louder than its semitone neighbours, 85 % or more | no |
| Effects match | length, loudness, brightness against the source | no |
| Raster time | count cycles of every `snd_frame` call; report the worst | no |
| Samples keep up | play with the screen on; no sample may be lost | no |
| Emulator agrees | same tune in `emu` and in `vsid`; compare registers and sound | yes |
| Real machines | test disk with digis and tunes, on a 6581 and an 8580 | hardware |

`vsid` records without a window, so this can run in CI:
`vsid -default -console -sounddev wav -soundarg out.wav -sidenginemodel 257 -limitcycles 6000000 x.sid`
(256 = 6581, 257 = 8580). It exits with status 1 at the cycle limit, which is normal here. In my test, adding `-warp` left the WAV
empty.

**Test material you already have:**

- Audio with matching notes, for judging transcription: stuka `kamerad.ogg` (rendered from `ichhatt.mid`), `germany.ogg` with
  `GERMANY.MID`, and seadrone `seasoundtrack.mp3` with `.mid`. All three line up in time (tempo within 0.5 %).
- 15 stuka effects with both the original WAV and a SID version made by hand: the target for 8.5.
- 29 MODs (28 in melee64, 1 in stuka), 8 S3Ms, and voice clips in inva64, puukko and villapaitapeli.
  stuka's `stukalied.mod` is a recording cut into samples, not notes: `inspect` should notice such files and send them
  to `transcribe`.

---

## 11. Go libraries

Tried with your own files, Go 1.27. **In use:** the first three and FLAC, plus `BurntSushi/toml` for project files. Not used: `gotracker` (the MOD
and S3M reader is our own and plays every effect tick by tick) and `gonum`.

| Job | Library | Licence | Result |
|---|---|---|---|
| MP3 | `github.com/tphakala/go-mp3` v0.6.0 | MIT | `seasoundtrack.mp3` decoded, 111.1 s |
| Ogg Vorbis | `github.com/jfreymuth/oggvorbis` | MIT | `germany.ogg` decoded, 54.2 s |
| MIDI | `gitlab.com/gomidi/midi/v2` | MIT | both files read; tracks and notes available |
| MOD, S3M, XM, IT | `github.com/gotracker/playback` v1.8.2 | MIT or Unlicense | pattern cells available; see below |
| FLAC | `github.com/mewkiz/flac` v1.0.14 | Unlicense | not tried |
| FFT | `gonum.org/v1/gonum` | BSD | not tried; already used by gotracker |
| Note-finding model | own small interpreter (21 kinds of operation) | - | works, after simplifying the model file once with Python. `gonnx` v1.1.0 cannot load the model; `yalue/onnxruntime_go` needs a separate C library |

**Problem found in `gotracker/playback`:** it refuses 15 of melee64's 26 ditty MODs ("invalid tracker module"). All 15
have 9 stray bytes after the last sample; cut those off and they load. So our reader works out the correct length from the MOD header and
trims the file first. If more such cases turn up, a MOD and S3M reader of our own is small (`mod2sid.py` and `s3m.py` show the size).

WAV needs no library. ffmpeg, when installed, is the fallback for other formats (M4A, Opus).

No Go version of reSID turned up, so `emu` is a port of loomrt's own SID code. It is good enough for previews and automatic
checks; VICE has the final word.

---

## 12. Milestones

| # | Content | Target | Result |
|---|---|---|---|
| **0** | `sid`, `emu`, PSID, `render` | same as VICE | built. Spectrum of own tunes: 0.96 correlation with VICE's `vsid`. `harmonia_small.sid` itself not compared |
| **1** | Wave path | villapaitapeli's clips in 29,357 bytes; level confirmed on real chips | **met:** 24,119 bytes for the 6 clips, `vq` at 8000 Hz, clarity 0.80. The game's own settings (4 bits, 5000 Hz) give 28,862 bytes and 0.77. **Not tried on real chips** |
| **2** | Tracker path | all melee64 MODs load | **met:** all 36 MODs and S3Ms |
| | | `battle.mod` about 635 bytes | **met:** 529 with the same settings, 1266 with all channels |
| | | `tense.s3m` menu part at most 472 | **missed:** 518 with automatic settings (548 for the whole song). `melody-bass-drums` leaves out 275 of its 418 notes, mostly chords. Choosing roles by hand, as your converter does, was not tried |
| | | `seasoundtrack.mid` under 3 KB | **missed:** 3170 bytes, or 2786 as `melody-bass-harmony` |
| **3** | Effects, voice sharing, `build` | one existing game builds with it | **met:** a copy of stuka builds with it and passes its own tests in VICE (below) |
| **4** | `vq`, `step2`, automatic choice | inva64's 24 clips in 49,000 bytes, clarity 0.76 | **met:** 48,993 bytes, 0.76 |
| **5** | Effects fitted from recordings | numbers of 8.5, **and** you like them | numbers met (5.21 dB); **nobody has listened yet** |
| **6** | Recordings to notes | numbers of 8.4 | bass met (94 %), melody 98 % / 89 % / 47 %. The 47 % (`seasoundtrack.mp3`) is below the 60 % of the test program's other method. SwiftF0 and drums not built |
| **7** | Web page | runs from the repository root | built, tested in Chromium and Firefox. Table of tracks and all simple settings added; own instruments, editing effects and whole projects are open |
| | XM/IT, GoatTracker export, `mahoney8`, formant speech | separately | open |

**The pilot: stuka** (milestone 3). A copy plays its 3 tunes and 15 effects with the library's players. Engine, siren, whistle and horn are still the game's own.

| Bytes, with code, data and variables | Game's own | Converted |
|---|---|---|
| Music | 1526 | 2339 |
| Effects | 720 | 1155 |
| Left in the game for code and variables | 855 | **53** |

- A player written for one game stays smaller than a general one. Here it just fits, after leaving out parts of the player.
- Average cost in flight: 43 cycles more per tick of 39,312, over 25 recorded flights.
- The conversion showed what was missing: switches for parts of the player, effects with a fixed voice, names and segments for the data, one tempo
  for a played MIDI file. It also showed a fault: a tune started in memory that held something else wrote that to the SID in its first frame.
- Different from the original: the Stuka-Lied has a frame of noise in its chords in place of the snare drum, explosions do not use the filter,
  effects start one frame later, and the hymn follows its MIDI file's average tempo (74.6 beats a minute, the game had 75.9).
- **Nobody has listened to it yet.**

Wave comes before tracker because it is short and tests the whole chain (read, convert, emit, play, measure) early.

---

## 13. Risks

| Risk | What to do |
|---|---|
| Transcribed MP3s disappoint | Expected. The output is an editable draft, and MIDI or modules stay the recommended source |
| Emulated SID differs from real chips, especially digis and the 6581 filter | Test disk in milestone 1; filter off by default |
| One format for all games is bigger or slower than custom ones | It is bigger: see the pilot in section 12. Player parts can be left out |
| Generic player too slow for tight games (kops64 rounds use about 99 % of a frame) | Up to 2368 cycles (38 raster lines) in the tests. Cycle report in `check`; effects-only build |
| Licences | Section 14 |

---

## 14. Decisions for you

Still open: 3. The licence is decided, the others follow my suggestion.

1. **Licence of the tool: MIT** (decided 2026-12-30), like skyway and choppingmall. All code in the library is new. Nothing below was copied;
   it matters if you want to add older code:
   - `sidconv` and loomrt's `cpu6502.c` and `sid.c` are marked GPLv2+. If you wrote them, you can also release them as MIT.
     The exception is `sidconv/music.go`, which follows ScummVM's Player_AD; the tool doesn't need it.
   - melee64 is GPLv2+ (derived from UQM) and stuka is GPLv3, so confirm which parts you wrote yourself.
   - Basic Pitch is Apache-2.0 and built in, with its licence text. SwiftF0 is MIT.
   - GoatTracker (GPLv2) and reSID (GPL) code stays out. Reading and writing their file formats is fine.
2. **NTSC: yes, in the data format**, tested in VICE with music and samples.
3. **Existing games: leave them as they are**, except one pilot in milestone 3.
4. **Test files:** put only freely usable ones in the repo. `tense.s3m` needs its author's permission, and UQM's music is
   CC BY-NC-SA. Other tests can read from the neighbouring game repos when present.

---

## 15. Sources

Your repositories, read 2026-12-30: melee64, kops64, seadrone, loomplayer, stuka, skortsi64, skyway, choppingmall, inva64,
puukko, villapaitapeli, slide64, spurguxreverse, tapankaikki. The numbers in section 2 come from their code and documents.

1. GoatTracker 2 readme, sections 4.3 and 6: <https://github.com/leafo/goattracker2> (mirror)
2. SID-Wizard: <https://sourceforge.net/projects/sid-wizard> (project description only)
3. ChiptuneSAK: <https://github.com/c64cryptoboy/ChiptuneSAK>
4. ADSR and hard restart: <https://codebase64.net/doku.php?id=base:classic_hard-restart_and_about_adsr_in_generally>
5. WAV2SID65: <https://github.com/Niederrheiner-KKB74/WAV2SID65>
6. "The C64 Digi", C=Hacking 20: <https://gist.github.com/munshkr/30f35e39905e63876ff7>
7. SounDemoN, "Vicious Sid Demo Routine Explained": <https://codebase64.net/doku.php?id=base:vicious_sid_demo_routine_explained>
8. Pex "Mahoney" Tufvesson, "Technical details of Musik Run/Stop":
   <https://livet.se/mahoney/c64-files/Musik_RunStop_Technical_Details_by_Pex_Mahoney_Tufvesson_v2.pdf>
9. SSDPCM2 V3: <https://csdb.dk/release/?id=162796>
10. SSDPCM1-Super: <https://csdb.dk/release/?id=156958>
11. Formant (Radwar): <https://codebase64.net/doku.php?id=base:formant>
12. WAV2VGM: <https://github.com/caiannello/WAV2VGM>, <https://hackaday.com/2024/11/12/wav2vgm-plays-audio-via-opl3-synthesis/>
13. SID type detection: <https://codebase64.net/doku.php?id=base:detecting_sid_type_-_safe_method>
14. Basic Pitch: <https://github.com/spotify/basic-pitch>
15. SSDPCM description and encoder (C): <https://github.com/Kagamiin/ssdpcm>
16. SwiftF0: <https://github.com/lars76/swift-f0>
17. Pitch detection benchmark: <https://github.com/lars76/pitch-benchmark> (same author as SwiftF0). F1: SwiftF0 0.781, CREPE 0.689,
    pYIN 0.506. HSPE is higher (0.825); I did not check its licence or size.
18. LakhNES: <https://arxiv.org/abs/1907.04868>
19. Su et al., "Automatic conversion of pop music into chiptunes for 8-bit pixel art": <https://lemonatsu.github.io/files/su17icassp.pdf>.
    The `audio8bit` program (<https://pypi.org/project/audio8bit/>) does something similar, but its licence forbids commercial use, so no code from it.
20. Synthesizer matching for animal sounds, table 1: <https://arxiv.org/abs/2210.10857>

The tests of sections 3.3, 7.1, 8.4 and 8.5 were run 2026-12-30 with the small programs in
`spikes/` (see its README), on emulated sound only. The tests of sections 4 and 11 are there too.
