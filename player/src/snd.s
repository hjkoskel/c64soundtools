; Copyright (c) 2026 Henri Koskela
; SPDX-License-Identifier: MIT
;
; snd.s - plays the data made by c64snd: music and sound effects (ca65).
;
; From C:   snd_init(); mus_bank(tunes); sfx_bank(effects); mus_play(0); sfx_play(3);
; Every frame, from the raster interrupt or the main loop:   jsr snd_frame
; Uses no zero page. A, X and Y are changed. FORMAT.md describes the data.
;
; Define before including, or with ca65 -D, to change what is built:
;   SND_MUSIC  1  music          SND_SFX   1  sound effects
;   SND_DIGI   0  set to 1 when digi.s is linked too: music rests while a sample plays
;   SFX_VOICES 2  voices effects may take: 1 = chords, 2 = and bass, 3 = and melody
;   HARD       2  frames of hard restart before a note
;   SFX_FIXED  0  1: the program chooses the voice of an effect (sfx_on in sfx.s)
; music.s has more, for games with little memory.

        .setcpu "6502"
.ifndef SND_MUSIC
SND_MUSIC = 1
.endif
.ifndef SND_SFX
SND_SFX = 1
.endif
.ifndef SND_DIGI
SND_DIGI = 0
.endif
.ifndef SFX_VOICES
SFX_VOICES = 2
.endif
.ifndef HARD
HARD = 2
.endif
; the switches of music.s that count here, too
.ifndef SND_NTSC
SND_NTSC = 1
.endif
.ifndef MUS_TABLE
MUS_TABLE = 1
.endif
.ifndef MUS_HELD
MUS_HELD = 1
.endif
; Other segments than CODE, RODATA and BSS: define SND_SEGMENTS, and .define SND_CODE, SND_RODATA and
; SND_BSS as their names, before including.
.ifndef SND_SEGMENTS
SND_SEGMENTS = 0
        .define SND_CODE "CODE"
        .define SND_RODATA "RODATA"
        .define SND_BSS "BSS"
.endif

SID     = $D400

        .export snd_init, snd_frame, snd_ntsc, snd_8580
        .export _snd_init := snd_init, _snd_frame := snd_frame
        .export _snd_ntsc := snd_ntsc, _snd_8580 := snd_8580
.if SND_DIGI
        .import digi_busy
.endif

        .segment SND_BSS
snd_ntsc: .res 1                ; 1 on an NTSC machine
snd_8580: .res 1                ; 1 with an 8580 SID
tmp:    .res 1
tmp2:   .res 1
        .segment SND_RODATA
vreg:   .byte 0, 7, 14
        .segment SND_CODE

; ---------------------------------------------------------------------------
; void snd_init(void): silence; finds the video standard and the SID version
snd_init:
        php
        sei
        ldx #$18
        lda #0
@clr:   sta SID,x
        dex
        bpl @clr
.if SND_MUSIC
        sta playing
.endif
.if SND_SFX
        sta e_hi
        sta e_hi+1
        sta e_hi+2
.endif
.if SND_MUSIC
.if MUS_HELD
        sta v_held
        sta v_held+1
        sta v_held+2
.endif
.endif
.if SND_NTSC
        ; the last raster line: $137 (PAL) or $106 (NTSC)
@l0:    lda $D012
@l1:    cmp $D012
        beq @l1
        bmi @l0
        ldx #0
        cmp #$20
        bcs :+
        inx
:       stx snd_ntsc
.else
        sta snd_ntsc
.endif
        ; the first value of a sawtooth tells the chip; not on a badline
        lda #$FF
@l2:    cmp $D012
        bne @l2
        sta SID+$12
        sta SID+$0E
        sta SID+$0F
        lda #$20
        sta SID+$12
        lda SID+$1B
        lsr
        lda #0
        rol
        eor #1
        sta snd_8580
        lda #0
        sta SID+$12
        sta SID+$0E
        sta SID+$0F
        lda #$0F
        sta SID+$18
.if SND_MUSIC && MUS_TABLE
        ; frequencies of 96 notes: the top octave from a table, the others are halves
        ldx #11
        ldy #11
.if SND_NTSC
        lda snd_ntsc
        beq @f
        ldy #23
.endif
@f:     lda toplo,y
        sta f_lo+84,x
        lda tophi,y
        sta f_hi+84,x
        dey
        dex
        bpl @f
        lda snd_ntsc            ; the 17th bit of B-7 on PAL
        eor #1
        lsr
        ldx #83
@h:     lda f_hi+12,x
        ror
        sta f_hi,x
        lda f_lo+12,x
        ror
        sta f_lo,x
        clc
        dex
        bpl @h
        lda #$FF                ; B-7 itself is out of reach
        sta f_lo+95
        sta f_hi+95
.endif
        plp
        rts

; ---------------------------------------------------------------------------
; snd_frame: once every frame
snd_frame:
.if SND_DIGI
        lda digi_busy
        beq :+
        rts
:
.endif
.if SND_SFX
        jsr sfx_frame
.endif
.if SND_MUSIC
        jmp mus_frame
.else
        rts
.endif

.if SND_MUSIC
        .include "music.s"
.endif
.if SND_SFX
        .include "sfx.s"
.endif
