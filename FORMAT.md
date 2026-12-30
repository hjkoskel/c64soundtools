# Data formats

What `c64snd` writes and the players in `player/src` read. There are three kinds of data: a **tune bank**, an
**effect table** and a **sample bank**. All of them can be loaded anywhere: offsets count from the start of the data.
16-bit values are low byte first. `$` marks hexadecimal numbers.

Every format has an encoder and a decoder in Go (`tune`, `sfx`, `digi`), and tests that play the encoded data with the
real 6502 code and compare the result.

## Tune bank

For `mus_bank`. Tunes in one bank share instruments, arpeggios, drums and repeated parts.

| Offset | Content |
|---|---|
| 0 | offset of the instruments |
| 2 | offset of the arpeggios, minus 4 (they are numbered from 1) |
| 4 | offset of the drums, minus 1 (numbered from 1) |
| 6 | number of tunes |
| 7 | not used, 0 |
| 8 | 10 bytes per tune, see below |

**Tune:** offsets of the streams of voices 1, 2 and 3 (0 = the voice is not used), then the tempo step for PAL and for NTSC.
Every frame the step is added to a 16-bit counter, and each overflow is one tick. So there is at most one tick per
frame, and one set of data plays at the right speed on both systems.

**Instrument** (8 bytes, at most 32):

| Byte | Content |
|---|---|
| 0 | control register, with the gate bit |
| 1, 2 | attack/decay, sustain/release |
| 3 | pulse width / 16 |
| 4 | pulse width change per frame; goes up and down between `$200` and `$E00` |
| 5 | vibrato: bits 0-2 depth (0 off, 1 deepest, 7 shallowest), bits 4-7 delay in units of 4 frames |
| 6 | control register for the first frame, 0 = the usual one |
| 7 | high byte of the frequency for the first frame, 0 = the note's own |

**Arpeggio** (4 bytes, at most 31): semitones added to the note, one per frame. `$80` = start again.

**Drums** (at most 256 bytes in all): one byte per drum with its position in this area. Each drum is attack/decay,
sustain/release, then a control register and a frequency high byte for each frame, and a 0 at the end.

**Voice stream:**

| Bytes | Meaning |
|---|---|
| `$00-$5E` | start this note (0 = C-0 = MIDI note 12), then wait for the current duration |
| `$60` | release the note, then wait |
| `$61` | go on as before, then wait |
| `$62` | end of the voice |
| `$63 lo hi` | jump (used for loops) |
| `$64 lo hi` | play a part |
| `$65` | end of the part. Parts do not contain other parts |
| `$66 lo hi n` | play a part, `n` semitones higher (signed) |
| `$67 n` | drum `n` starts together with the next `$00-$61`; afterwards the voice's note returns |
| `$68 pl ph nl nh` | new tempo step, PAL and NTSC |
| `$69` | the next note changes only the pitch, the envelope goes on |
| `$80-$BF` | duration 1-64 ticks, until changed |
| `$C0-$DF` | instrument 0-31, until changed |
| `$E0-$FF` | arpeggio 1-31, until changed; `$E0` = none |

A note is heard two frames after its tick (`HARD` in `snd.s`): the player uses them to bring the envelope to zero, which
makes every attack sound the same.

The stream commands `$00-$65`, `$80-$BF` and `$C0-$DF` mean the same as in melee64. The header and the instruments differ, so
melee64's finished data cannot be played as it is.

## Effect table

For `sfx_bank`. One 16-bit offset per effect (at most 128), then the effects:

| Bytes | Content |
|---|---|
| 1 | priority; a running effect is replaced only by one of the same or a higher priority |
| 10 per segment | see below |
| 1 | 0 = end |

**Segment:** control register with the gate bit, attack/decay, sustain/release, frequency (2), change of the frequency per frame (2,
signed), pulse width / 16, frames with the gate on, frames after that with the gate off.

Effects take voice 3 first, then voice 2, and voice 1 only if `SFX_VOICES` is 3. The music goes on silently underneath.
Effects do not use the filter.

## Sample bank

For `digi_bank`. Samples are 4 bits and play through the volume register, from a timer interrupt (NMI).

| Offset | Content |
|---|---|
| 0 | codec: 0 `pcm4`, 1 `vq`, 2 `step2` |
| 1 | samples per byte: 2, or for `vq` the length of a pattern (3 to 16) |
| 2 | `vq`: offset of the patterns |
| 4 | timer value for PAL |
| 6 | timer value for NTSC |
| 8 | per clip (at most 62): offset and number of bytes |

| Codec | Data | Highest rate |
|---|---|---|
| `pcm4` | two samples per byte, high half first | 8000 Hz |
| `vq` | each byte is the number of a pattern of L samples. The patterns are stored as L tables of 256 bytes: first all first samples, and so on | 8000 Hz |
| `step2` | blocks of 9 bytes: step sizes `a` (high half) and `b`, then 32 codes of 2 bits, lowest bits first: +a, −a, +b, −b. A clip starts from level 8 | 6000 Hz |

Playing takes much of the processor. What is left for the program on a PAL machine, with the screen on:

| | 4000 Hz | 5000 Hz | 6000 Hz | 7000 Hz | 8000 Hz |
|---|---|---|---|---|---|
| `pcm4` | | 48 % | 37 % | 28 % | 14 % |
| `vq`, 4 samples per byte | | | | 27 % | 17 % |
| `step2` | 46 % | 33 % | 19 % | - | - |

**Sample players must count.** With the screen on, the video chip stops the processor for about 40 cycles on every eighth line. At high rates a
timer interrupt then comes before the one before is finished, and is lost: the sound gets slower and distorted. `digi.s` lets timer B count
the samples that are due and catches up. An emulator without a screen does not show the problem.

## Order of register writes

Both players open the gate first and write the envelope registers after it. The other way round, a long release that is set just before
the gate opens can delay the attack by up to 33 ms, or drop a note that lasts one frame. Keep this order in your own players.
