; Copyright (c) 2026 Henri Koskela
; SPDX-License-Identifier: MIT
;
; sfx.s - part of snd.s
;
; An effect: priority, then segments of 10 bytes, then 0.
; Segment: control, AD, SR, frequency (2), change per frame (2), pulse width / 16,
;          frames with the gate on, frames after that

; SFX_FIXED = 1: the program chooses the voice, with sfx_on instead of sfx_play.

.ifndef SFX_FIXED
SFX_FIXED = 0
.endif
        .export sfx_bank, sfx_stop
        .export _sfx_bank := sfx_bank, _sfx_stop := sfx_stop
.if SFX_FIXED
        .export sfx_on
.else
        .export sfx_play
        .export _sfx_play := sfx_play
.endif

        .segment SND_BSS
e_lo:   .res 3                  ; next segment; high byte 0: no effect
e_hi:   .res 3
e_prio: .res 3
e_cnt:  .res 3                  ; frames to the next phase
e_ph:   .res 3                  ; phase: 0 load a segment, 1 gate on, 2 gate off
e_ctrl: .res 3
e_flo:  .res 3
e_fhi:  .res 3
e_slo:  .res 3
e_shi:  .res 3
e_off:  .res 3
x_lo:   .res 1
x_hi:   .res 1

        .segment SND_CODE
; void __fastcall__ sfx_bank(const void *effects)
sfx_bank:
        sta x_lo
        stx x_hi
        rts

.if SFX_FIXED
; Effect A (0 to 127) on voice X (0 to 2, one of the last SFX_VOICES), unless a more important one is there.
sfx_on:
.else
; void __fastcall__ sfx_play(unsigned char effect)   0 to 127
; Takes a free voice, else one with an effect that is not more important, else does nothing.
sfx_play:
.endif
        php
        sei
        asl
        tay
        lda x_lo
        sta sg+1
        lda x_hi
        sta sg+2
        jsr sg                  ; the address of the effect
        clc
        adc x_lo
        pha
        iny
        jsr sg
        adc x_hi
        sta sg+2
        pla
        sta sg+1
        ldy #0
        jsr sg
        sta tmp                 ; its priority
.if SFX_FIXED
        lda e_hi,x
        beq @take
.else
        ldx #2
@free:  lda e_hi,x
        beq @take
        dex
        cpx #2-SFX_VOICES
        bne @free
        ldx #2
        ldy #2                  ; y: the least important voice
@low:   lda e_prio,x
        cmp e_prio,y
        bcs :+
        txa
        tay
:       dex
        cpx #2-SFX_VOICES
        bne @low
        tya
        tax
.endif
        lda tmp
        cmp e_prio,x
        bcc @drop
@take:  lda tmp
        sta e_prio,x
        clc
        lda sg+1
        adc #1
        sta e_lo,x
        lda sg+2
        adc #0
        sta e_hi,x
        lda #1
        sta e_cnt,x
.if SND_MUSIC
        sta v_held,x
.endif
        lda #0
        sta e_ph,x
        ldy vreg,x              ; silence for one frame, so that the envelope starts clean
        sta SID+4,y
        sta SID+5,y
        sta SID+6,y
@drop:  plp
        rts

; void sfx_stop(void)
sfx_stop:
        php
        sei
        ldx #2
@v:     lda e_hi,x
        beq @n
        jsr sfx_end
@n:     dex
        bpl @v
        plp
        rts

sfx_end:
        ldy vreg,x
        lda #0
        sta e_hi,x
        sta SID+4,y
.if SND_MUSIC
        sta v_held,x
        lda #1                  ; the music's note comes back
        sta v_new,x
.endif
        rts

sg:     lda $FFFF,y
        rts

sfx_frame:
        ldx #2
@v:     lda e_hi,x
        beq @n
        jsr @one
@n:     dex
        cpx #2-SFX_VOICES
        bne @v
        rts

@one:   dec e_cnt,x
        beq @phase
        lda e_ph,x
        cmp #1
        bne @r
        clc                     ; the pitch slides while the gate is on
        lda e_flo,x
        adc e_slo,x
        sta e_flo,x
        lda e_fhi,x
        adc e_shi,x
        sta e_fhi,x
        ldy vreg,x
        lda e_flo,x
        sta SID,y
        lda e_fhi,x
        sta SID+1,y
@r:     rts

@phase: lda e_ph,x
        cmp #1
        bne @load
        lda e_off,x             ; the gate closes
        beq @load
        sta e_cnt,x
        inc e_ph,x
        ldy vreg,x
        lda e_ctrl,x
        and #$FE
        sta SID+4,y
        rts

@load:  lda e_lo,x
        sta sg+1
        lda e_hi,x
        sta sg+2
        ldy #0
        jsr sg
        bne :+
        jmp sfx_end
:       sta e_ctrl,x
        lda vreg,x              ; copy to the registers
        sta tmp
        ldy #3
        jsr sg
        sta e_flo,x
        ldy tmp
        sta SID,y
        ldy #4
        jsr sg
        sta e_fhi,x
        ldy tmp
        sta SID+1,y
        ldy #5
        jsr sg
        sta e_slo,x
        iny
        jsr sg
        sta e_shi,x
        iny
        jsr sg                  ; pulse width
        pha
        lsr
        lsr
        lsr
        lsr
        ldy tmp
        sta SID+3,y
        pla
        asl
        asl
        asl
        asl
        sta SID+2,y
        ldy #8
        jsr sg
        sta e_cnt,x
        iny
        jsr sg
        sta e_off,x
        lda e_ctrl,x
        ldy tmp
        sta SID+4,y             ; the gate, and only then the envelope (see music.s)
        ldy #1
        jsr sg                  ; AD
        ldy tmp
        sta SID+5,y
        ldy #2
        jsr sg                  ; SR
        ldy tmp
        sta SID+6,y
        lda #1
        sta e_ph,x
        clc
        lda sg+1
        adc #10
        sta e_lo,x
        bcc :+
        inc e_hi,x
:       rts
