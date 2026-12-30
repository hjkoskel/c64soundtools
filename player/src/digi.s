; Copyright (c) 2026 Henri Koskela
; SPDX-License-Identifier: MIT
;
; digi.s - plays samples made by c64snd through the volume register, from the NMI (ca65).
;
; From C:   digi_bank(samples); digi_play(0); while (digi_busy) ;
; Needs snd.s built with SND_DIGI = 1, and snd_init first. Takes the whole SID and both timers of
; CIA 2 while it plays; the program goes on. The data must not lie under a ROM that is switched in.

        .setcpu "6502"
        .import snd_ntsc, snd_8580
        .export digi_bank, digi_play, digi_stop, digi_busy
        .export _digi_bank := digi_bank, _digi_play := digi_play, _digi_stop := digi_stop
        .export _digi_busy := digi_busy

.ifndef DIGI_PCM4
DIGI_PCM4 = 1                   ; 4 bits, two samples per byte
.endif
.ifndef DIGI_VQ
DIGI_VQ = 1                     ; codebook
.endif
.ifndef DIGI_STEP2
DIGI_STEP2 = 1                  ; 2-bit steps
.endif

SID     = $D400

        .segment "BSS"
digi_busy: .res 1
d_lo:   .res 1
d_hi:   .res 1
cn_lo:  .res 1                  ; bytes left
cn_hi:  .res 1
phase:  .res 1
dtmp:   .res 1
perbyte: .res 1
cbhi:   .res 1
nib:    .res 1
blk:    .res 1                  ; step2: bytes left in the block
steps:  .res 8                  ;   what the four codes add, for this block and the next
head:   .res 1
due:    .res 1                  ; timer B as it should be when no sample is due
off:    .res 1                  ; 1 while late samples are played with interrupts off

; The end of an interrupt. The video chip stops the CPU for 40 cycles on every eighth line, so a
; sample can be due before the one before is done, and its interrupt is lost. Timer B counts the
; samples that are due: if there is one more, play it now. The interrupt is acknowledged when all
; else is done, so the next one may come at any time after that.
.macro  done
        dec due
        lda $DD0D
        lda due
        cmp $DD06
        bne missed
        pla
        rti
.endmacro

        .segment "CODE"
; void __fastcall__ digi_bank(const void *samples)
digi_bank:
        sta d_lo
        stx d_hi
        rts

dg:     lda $FFFF,y
        rts

; void __fastcall__ digi_play(unsigned char clip)   0 to 61
digi_play:
        pha
        jsr digi_stop
        lda d_lo
        sta dg+1
        lda d_hi
        sta dg+2
        pla
        asl
        asl
        adc #8
        tay
        jsr dg                  ; the clip: offset, bytes
        clc
        adc d_lo
        sta src+1
        iny
        jsr dg
        adc d_hi
        sta src+2
        iny
        jsr dg
        sta cn_lo
        iny
        jsr dg
        sta cn_hi
        ldx #<nmi_pcm
        ldy #>nmi_pcm
        stx dtmp
        sty nib
        ldy #1
        jsr dg
        sta perbyte
        sta phase
        dey
        jsr dg                  ; the codec
.if DIGI_STEP2
        cmp #2
        beq @step
.endif
        ldx cn_lo               ; count so that both bytes can go down to 0
        beq :+
        inc cn_hi
:
.if DIGI_VQ
        cmp #1
        bne @novq
        ldx #<nmi_vq
        stx dtmp
        ldx #>nmi_vq
        stx nib
        ldy #2
        jsr dg
        clc
        adc d_lo
        sta cb+1
        iny
        jsr dg
        adc d_hi
        sta cbhi
        sta cb+2
        jsr src0
        sta vx+1
        jmp @vec
@novq:
.endif
.if DIGI_STEP2
        jmp @vec
@step:
        ldx #<nmi_step
        stx dtmp
        ldx #>nmi_step
        stx nib
        lda #8
        sta sv+1
        ldy #1                  ; begin with an empty byte, while the first block is prepared
        sty phase
        dey
        sty nb+1
        sty st+1
        sty steps
        lda #sj_head-sj-2
        sta sj+1
        clc                     ; from here on cn is the end of the clip
        lda src+1
        adc cn_lo
        sta cn_lo
        lda src+2
        adc cn_hi
        sta cn_hi
.endif
@vec:   lda dtmp
        sta replay+1
        sta $0318
        sta $FFFA
        lda nib
        sta replay+2
        sta $0319
        sta $FFFB

        ; a steady level for the volume register to work on: the voices are held at the top on a
        ; 6581 and at the bottom on an 8580, which is loudest on each
        ldx #14
@hold:  lda #0
        sta SID,x
        sta SID+1,x
        sta SID+5,x
        lda #$FF
        sta SID+2,x
        sta SID+3,x
        lda #$F0
        sta SID+6,x
        lda #$49
        ldy snd_8580
        beq :+
        lda #$41
:       sta SID+4,x
        txa
        sec
        sbc #7
        tax
        bpl @hold
        lda #0
        sta SID+$17
        lda #8
        sta SID+$18
        sta pv+1
        sta vv+1
        lda #1
        sta digi_busy

        ldy #4
        lda snd_ntsc
        beq :+
        ldy #6
:       jsr dg
        sta $DD04
        iny
        jsr dg
        sta $DD05
        lda #0
        sta off
        lda #$FF                ; timer B counts the underflows of timer A
        sta due
        sta $DD06
        sta $DD07
        lda #$51
        sta $DD0F
        lda #$7F
        sta $DD0D
        lda $DD0D
        lda #$81
        sta $DD0D
        lda #$11
        sta $DD0E
        rts

; void digi_stop(void)
digi_stop:
        lda #$7F
        sta $DD0D
        lda $DD0D
        lda digi_busy
        beq @r
        lda #0
        sta digi_busy
        sta SID+4
        sta SID+11
        sta SID+18
        sta SID+6
        sta SID+13
        sta SID+20
        lda #$0F
        sta SID+$18
@r:     rts

; the next byte; the carry is set when there are no more
src0:
src:    lda $FFFF
        inc src+1
        bne :+
        inc src+2
:       rts

last:   jsr digi_stop           ; this acknowledges, too
        pla
        rti

nmi_pcm:
        pha
pv:     lda #8
        sta SID+$18
.if DIGI_PCM4
        dec phase
        bne dn_lo
        lda nib2                ; the second half of the byte
        and #15
        sta pv+1
        lda #2
        sta phase
        done
dn_lo:  lda cn_lo
        ora cn_hi
        beq last
        jsr src
        sta nib2
        lsr
        lsr
        lsr
        lsr
        sta pv+1
        dec cn_lo
        bne :+
        dec cn_hi
:
.endif
        done
        .segment "BSS"
nib2:   .res 1
        .segment "CODE"

.if DIGI_VQ
nmi_vq: pha
vv:     lda #8
        sta SID+$18
        stx vsx+1
vx:     ldx #0
cb:     lda $FFFF,x             ; the next sample of the codeword
        sta vv+1
        inc cb+2
        dec phase
        bne vsx
        lda perbyte
        sta phase
        lda cbhi
        sta cb+2
        dec cn_lo
        bne :+
        dec cn_hi
        beq vend
:       jsr src
        sta vx+1
vsx:    ldx #0
        done
vend:   ldx vsx+1
        jmp last
.endif

; One more sample is due. It is played with interrupts off. However many follow, the stack holds
; only one return to `resume`. (In the middle of the file, to be in reach of all.)
missed: lda off
        bne more
        lda #1
        sta $DD0D
        lda due                 ; an interrupt may have played it just now
        cmp $DD06
        beq enable
        inc off
        lda #>resume
        pha
        lda #<resume
        pha
        php
replay: jmp $FFFF
more:   pla
        jmp replay
resume: dec off
        lda digi_busy           ; not if that was the last sample
        beq :+
enable: lda #$81                ; if a sample is due by now, this starts the interrupt
        sta $DD0D
:       pla
        rti

.if DIGI_STEP2
; 32 samples in 9 bytes: the two step sizes, then 2 bits per sample. The work for the next block is
; spread over the last four samples of a block, so that no interrupt takes much more than 164 cycles.
nmi_step:
        pha
sv:     lda #8
        sta SID+$18
        stx ssx+1
nb:     lda #0                  ; the codes
        and #3
st:     ora #0                  ; 0 or 4: which half of `steps`
        tax
        lda sv+1
        clc
        adc steps,x
        sta sv+1
        lsr nb+1
        lsr nb+1
        dec phase
        beq sj
ssx:    ldx #0
        done

sj:     beq sj_code             ; always; the distance changes with the job
        .assert sj_go-sj-2 < 128, error, "a job is out of reach"

sj_stop:
        ldx ssx+1
        jmp last

sj_code:                        ; four more codes
        jsr stepbyte
        bcs sj_last
        sta nb+1
        lda #4
        sta phase
        dec blk
        bne ssx
        lda #sj_head-sj-2
sj_next:
        sta sj+1                ; the next job comes with the next sample
        lda #1
        sta phase
        bne ssx

sj_head:                        ; the step sizes of the next block
        jsr stepbyte
        sta head
        lda #sj_a-sj-2
        bne sj_next

sj_a:   lda st+1
        eor #4
        tax
        lda head
        lsr
        lsr
        lsr
        lsr
        sta steps,x
        eor #$FF
        clc
        adc #1
        sta steps+1,x
        lda #sj_b-sj-2
        bne sj_next

sj_b:   lda st+1
        eor #4
        tax
        lda head
        and #15
        sta steps+2,x
        eor #$FF
        clc
        adc #1
        sta steps+3,x
        lda #sj_go-sj-2
        bne sj_next

sj_go:  jsr stepbyte            ; the first codes of the new block
        bcs sj_last
        sta nb+1
        lda st+1
        eor #4
        sta st+1
        lda #4
        sta phase
        lda #7
        sta blk
        lda #sj_code-sj-2
        sta sj+1
        jmp ssx

sj_last:                        ; no more: the last sample is still to be played
        lda #sj_stop-sj-2       ; this is 0, so no bne
        jmp sj_next

        ; the next byte, or carry set
stepbyte:
        lda src+1
        cmp cn_lo
        bne :+
        lda src+2
        cmp cn_hi
        beq :++
:       jsr src
        clc
:       rts
.endif
