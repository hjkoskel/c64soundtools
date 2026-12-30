; Copyright (c) 2026 Henri Koskela
; SPDX-License-Identifier: MIT
;
; music.s - part of snd.s
;
; A game with little memory can leave out what its tunes do not use ("c64snd build" tells what they
; need). Set these to 0 before including, or with ca65 -D:
;   SND_NTSC     tempo and pitch for NTSC machines
;   MUS_TABLE    192 bytes of variables with all frequencies. Without it they are calculated,
;                which takes up to 200 cycles more per voice and frame; for PAL only
;   MUS_PARTS    repeated parts             MUS_TEMPO    changes of the tempo
;   MUS_ARP      chords as arpeggios        MUS_DRUMS    drums
;   MUS_VIBRATO  vibrato                    MUS_PULSE    changes of the pulse width
;   MUS_FIRST    another waveform or pitch in the first frame of a note
;   MUS_HELD     sound effects can take a voice (needed with SND_SFX)

.ifndef SND_NTSC
SND_NTSC = 1
.endif
.ifndef MUS_TABLE
MUS_TABLE = 1
.endif
.ifndef MUS_PARTS
MUS_PARTS = 1
.endif
.ifndef MUS_TEMPO
MUS_TEMPO = 1
.endif
.ifndef MUS_ARP
MUS_ARP = 1
.endif
.ifndef MUS_DRUMS
MUS_DRUMS = 1
.endif
.ifndef MUS_VIBRATO
MUS_VIBRATO = 1
.endif
.ifndef MUS_PULSE
MUS_PULSE = 1
.endif
.ifndef MUS_FIRST
MUS_FIRST = 1
.endif
.ifndef MUS_HELD
MUS_HELD = 1
.endif
.if SND_NTSC && (!MUS_TABLE)
        .error "MUS_TABLE = 0 needs SND_NTSC = 0"
.endif

        .export mus_bank, mus_play, mus_stop, mus_playing, mus_volume
        .export _mus_bank := mus_bank, _mus_play := mus_play, _mus_stop := mus_stop
        .export _mus_playing := playing, _mus_volume := mus_volume
mus_playing = playing

        .segment SND_RODATA
; the top octave, C-7 to B-7, PAL then NTSC (B-7 on PAL needs 17 bits: the top bit is in the code)
toplo:  .byte <35641,<37760,<40005,<42384,<44904,<47574,<50403,<53401,<56576,<59940,<63504,<1744
.if SND_NTSC
        .byte <34334,<36376,<38539,<40831,<43259,<45831,<48556,<51444,<54503,<57743,<61177,<64815
.endif
tophi:  .byte >35641,>37760,>40005,>42384,>44904,>47574,>50403,>53401,>56576,>59940,>63504,>1744
.if SND_NTSC
        .byte >34334,>36376,>38539,>40831,>43259,>45831,>48556,>51444,>54503,>57743,>61177,>64815
.endif

        .segment SND_BSS
playing: .res 1                 ; 0 when no tune plays
b_lo:   .res 1                  ; the bank
b_hi:   .res 1
s_lo:   .res 1                  ; tempo: added to the counter every frame
s_hi:   .res 1
c_lo:   .res 1
c_hi:   .res 1
tie:    .res 1
drum:   .res 1
.if MUS_TABLE
f_lo:   .res 96
f_hi:   .res 96
.endif
; per voice
.if MUS_HELD
v_held: .res 3                  ; a sound effect has the voice
.endif
v_all:                          ; mus_play clears these
v_lo:   .res 3                  ; stream position; high byte 0: no more notes
v_hi:   .res 3
.if MUS_PARTS
r_lo:   .res 3                  ; where a part returns to
r_hi:   .res 3
v_move: .res 3                  ; transpose of the part
.endif
v_dur:  .res 3
v_cnt:  .res 3                  ; ticks to the next event
v_ins:  .res 3                  ; instrument * 8
.if MUS_ARP
v_arp:  .res 3                  ; arpeggio * 4, 0 for none
v_apos: .res 3
.endif
v_note: .res 3
v_next: .res 3                  ; frames until the pending event
v_what: .res 3                  ; pending: bit 0 note, 1 tied, 2 release, 3 drum
.if MUS_DRUMS
v_pdrum: .res 3
.endif
v_new:  .res 3                  ; the envelope registers must be written
v_ctrl: .res 3
v_ad:   .res 3
v_sr:   .res 3
v_flo:  .res 3
v_fhi:  .res 3
v_plo:  .res 3
v_phi:  .res 3
.if MUS_PULSE
v_psw:  .res 3
v_pdn:  .res 3                  ; pulse width goes down
.endif
.if MUS_VIBRATO
v_vib:  .res 3                  ; vibrato strength, 0 for none
v_vdel: .res 3                  ; frames until it starts
v_vpos: .res 3
v_dlo:  .res 3
v_dhi:  .res 3
.endif
.if MUS_FIRST
v_atk:  .res 3                  ; first frame: waveform and pitch
v_atf:  .res 3
.endif
.if MUS_DRUMS
v_drum: .res 3                  ; position in the drum program, 0 for none
.endif
v_end:

        .segment SND_CODE

; void __fastcall__ mus_bank(const void *bank)
mus_bank:
        sta b_lo
        stx b_hi
        php
        sei
        lda #0
        sta playing
        lda b_lo
        ldx b_hi
        jsr sethd
        ldy #0
        jsr word                ; instruments
        sta ins+1
        stx ins+2
        jsr word
.if MUS_ARP
        sta arp+1
        stx arp+2
.endif
.if MUS_DRUMS
        jsr word
        ldy #drumfix2-drumfix-1
@d:     pha                     ; every place that reads the drums
        sty tmp
        lda drumfix2,y
        sta @hi+1
        sta @hi2+1
        lda drumfix,y
        sta @hi
        clc
        adc #1
        sta @hi2
        bcc :+
        inc @hi2+1
:       pla
        jsr @put
        ldy tmp
        dey
        bpl @d
.endif
        plp
        rts
.if MUS_DRUMS
@put:   .byte $8D               ; sta
@hi:    .word $FFFF
        pha
        txa
        .byte $8D
@hi2:   .word $FFFF
        pla
        rts
drumfix:  .byte <(dr0+1), <(dr1+1), <(dr2+1), <(dr3+1)
drumfix2: .byte >(dr0+1), >(dr1+1), >(dr2+1), >(dr3+1)
.endif

sethd:  sta hd+1
        stx hd+2
        rts
; the next word at y, made an address: low byte in A, high byte in X
word:   jsr hd
        clc
        adc b_lo
        pha
        iny
        jsr hd
        adc b_hi
        tax
        iny
        pla
        rts
hd:     lda $FFFF,y
        rts

; void __fastcall__ mus_play(unsigned char tune)
mus_play:
        php
        sei
        pha
        jsr mus_stop
        ldx #v_end-v_all-1
        lda #0
@clr:   sta v_all,x
        dex
        bpl @clr
        lda b_hi
        sta hd+2
        lda b_lo
        clc
        adc #8
        bcc @c0
        inc hd+2
@c0:    sta hd+1
        pla
        tax
        beq @at
@mul:   lda hd+1
        clc
        adc #10
        sta hd+1
        bcc :+
        inc hd+2
:       dex
        bne @mul
@at:    ldy #0
        ldx #0
@v:     jsr hd                  ; offset 0: the voice is not used
        sta tmp
        iny
        jsr hd
        dey
        ora tmp
        beq @none
        stx tmp
        jsr word
        sta tmp2
        txa
        ldx tmp
        sta v_hi,x
        lda tmp2
        sta v_lo,x
        dey
        dey
@none:  iny
        iny
        lda #1
        sta v_cnt,x
        inx
        cpx #3
        bne @v
.if SND_NTSC
        lda snd_ntsc
        beq :+
        iny
        iny
:
.endif
        jsr hd
        sta s_lo
        iny
        jsr hd
        sta s_hi
        lda #$FF                ; the first frame is a tick
        sta c_lo
        sta c_hi
        lda #1
        sta playing
        plp
        rts

; void mus_stop(void)
mus_stop:
        php
        sei
        ldx #2
@v:     lda #0
        sta v_hi,x
.if MUS_HELD
        lda v_held,x
        bne @n
.endif
        ldy vreg,x
        lda #0
        sta SID+4,y
        sta SID+5,y
        sta SID+6,y
@n:     dex
        bpl @v
        lda #0
        sta playing
        plp
        rts

; void __fastcall__ mus_volume(unsigned char volume)   0 to 15, effects too
mus_volume:
        and #15
        sta SID+$18
        rts

; ---------------------------------------------------------------------------
mus_frame:
        lda playing
        bne :+
        rts
:       clc
        lda c_lo
        adc s_lo
        sta c_lo
        lda c_hi
        adc s_hi
        sta c_hi
        bcc @frame
        ldx #2
@tick:  lda v_hi,x
        beq @t
        dec v_cnt,x
        bne @t
        jsr read
@t:     dex
        bpl @tick
@frame: ldx #2
@f:     jsr voice
        dex
        bpl @f
        lda v_hi                ; the tune is over when all voices are
        ora v_hi+1
        ora v_hi+2
        bne @go
        ora v_next
        ora v_next+1
        ora v_next+2
        sta playing
@go:    rts

; --- the next event of voice x -------------------------------------------
getb:
get:    lda $FFFF
        inc get+1
        bne :+
        inc get+2
:       rts

read:   lda v_lo,x
        sta get+1
        lda v_hi,x
        sta get+2
        lda #0
        sta tie
.if MUS_DRUMS
        sta drum
.endif
next:   jsr getb
        cmp #$60
        bcs :+
        jmp note
:       cmp #$80
        bcs state
        cmp #$61
        beq keep
        bcs :+
        lda v_next,x            ; $60: release; if one is on its way already, let it be
        beq @rel
        lda v_what,x
        cmp #4
        bne @rel
.if MUS_DRUMS
        lda drum
.else
        lda #0
.endif
        beq towait
@rel:   lda #4
        bne pend
towait: jmp wait
:       cmp #$63
        bne :+
        jmp jump
:       bcs :+
        lda #0                  ; $62: the end
        sta v_hi,x
        lda #4
        sta v_what,x
        lda #HARD+1
        sta v_next,x
        rts
:
.if MUS_PARTS
        cmp #$65
        beq return
        bcc gocall
        cmp #$67
.if MUS_DRUMS
        beq cdrum
.endif
        bcc gocall
.elseif MUS_DRUMS
        cmp #$67
        beq cdrum
.endif
.if MUS_TEMPO
        cmp #$68
        bne :+
        jmp tempo
:
.endif
        sta tie                 ; $69
        jmp next
.if MUS_PARTS
gocall: jmp call
.endif

state:  cmp #$C0
        bcs :+
        and #$3F                ; duration
        clc
        adc #1
        sta v_dur,x
        jmp next
:
.if MUS_ARP
        cmp #$E0
        bcs :+
.endif
        asl                     ; instrument
        asl
        asl
        sta v_ins,x
        jmp next
.if MUS_ARP
:       asl                     ; arpeggio
        asl
        and #$7C
        sta v_arp,x
        jmp next
.endif

.if MUS_DRUMS
cdrum:  jsr getb
        sta drum
        jmp next

keep:   lda drum
        beq wait
        lda #0
pend:   ldy drum                ; A: what to do when the hard restart is over
        beq :+
        ora #8
:       sta v_what,x
        tya
        sta v_pdrum,x
.else
keep = wait
pend:   sta v_what,x
.endif
        lda #HARD+1
        sta v_next,x
wait:   lda v_dur,x
        sta v_cnt,x
        lda get+1
        sta v_lo,x
        lda get+2
        sta v_hi,x
        rts

.if MUS_PARTS
return: lda r_lo,x
        sta get+1
        lda r_hi,x
        sta get+2
        lda #0
        sta v_move,x
        jmp next

call:   sta tmp                 ; $64 or $66
        jsr target
        lda tmp
        cmp #$66
        bne :+
        jsr getb
        sta v_move,x
:       lda get+1
        sta r_lo,x
        lda get+2
        sta r_hi,x
        jmp go
.endif
jump:   jsr target
go:     lda tg_lo
        sta get+1
        lda tg_hi
        sta get+2
        jmp next
target: jsr getb
        clc
        adc b_lo
        sta tg_lo
        php
        jsr getb
        plp
        adc b_hi
        sta tg_hi
        rts

.if MUS_TEMPO
tempo:  ldy #3
@t:     jsr getb
        sta tm,y
        dey
        bpl @t
.if SND_NTSC
        ldy snd_ntsc
        bne :+
        ldy #2
        bne @s
:       ldy #0
.else
        ldy #2
.endif
@s:     lda tm+1,y
        sta s_lo
        lda tm,y
        sta s_hi
        jmp next
.endif

note:
.if MUS_PARTS
        clc
        adc v_move,x
.endif
        sta v_note,x
        ldy tie
        beq :+
        lda #2
        jmp pend
:       lda #1
        jmp pend

        .segment SND_BSS
tg_lo:  .res 1
tg_hi:  .res 1
.if MUS_TEMPO
tm:     .res 4
.endif
        .segment SND_CODE

; --- one frame of voice x ------------------------------------------------
voice:  lda v_next,x
        bne :+
        jmp run
:       cmp #HARD+1
        bne vc_cnt
        lda v_what,x            ; the first frame: get the envelope to zero
        and #9
        beq vc_cnt
.if MUS_HELD
        lda v_held,x
        bne vc_cnt
.endif
        ldy vreg,x
        lda v_ctrl,x
        and #$FE
        sta v_ctrl,x
        sta SID+4,y
        lda #0
        sta SID+5,y
        sta SID+6,y
.if MUS_DRUMS
        sta v_drum,x
.endif
        dec v_next,x
        rts
vc_cnt: dec v_next,x
        beq vc_fire
        lda v_what,x            ; wait without touching the voice, unless it goes on
        and #9
        beq run0
        rts
run0:   jmp run

vc_fire:
.if MUS_DRUMS
        lda v_what,x
        and #8
        beq :+
        ldy v_pdrum,x
dr0:    lda $FFFF,y             ; start of the drum's program
        sta v_drum,x
        tay
dr1:    lda $FFFF,y
        sta v_dad,x
        iny
dr2:    lda $FFFF,y
        sta v_dsr,x
        iny
        tya
        sta v_drum,x
        lda #1
        sta v_dnew,x
:
.endif
        lda v_what,x
        lsr
        bcs vc_start
        lsr
        bcs vc_tied
        lsr
        bcc run0
        lda v_ctrl,x            ; release
        and #$FE
        sta v_ctrl,x
        jmp run

vc_start: ldy v_ins,x
        jsr ins
        sta v_ctrl,x
        jsr ins
        sta v_ad,x
        jsr ins
        sta v_sr,x
        jsr ins
        sta tmp
        asl
        asl
        asl
        asl
        sta v_plo,x
        lda tmp
        lsr
        lsr
        lsr
        lsr
        sta v_phi,x
        jsr ins
.if MUS_PULSE
        sta v_psw,x
.endif
        jsr ins
.if MUS_VIBRATO
        sta tmp
        and #7
        sta v_vib,x
        lda tmp
        lsr
        lsr
        and #$3C
        sta v_vdel,x
.endif
.if MUS_FIRST
        jsr ins
        sta v_atk,x
        jsr ins
        sta v_atf,x
.endif
        lda #0
.if MUS_ARP
        sta v_apos,x
.endif
.if MUS_VIBRATO
        sta v_vpos,x
.endif
.if MUS_PULSE
        sta v_pdn,x
.endif
        lda #1
        sta v_new,x
vc_tied: ldy v_note,x
.if MUS_TABLE
        lda f_lo,y
        sta v_flo,x
        lda f_hi,y
        sta v_fhi,x
.else
        jsr freq
.endif
.if MUS_VIBRATO && MUS_TABLE
        lda v_vib,x             ; the step of the vibrato: a part of a semitone
        beq run
        sty tmp
        sec
        lda f_lo+1,y
        sbc f_lo,y
        sta v_dlo,x
        lda f_hi+1,y
        sbc f_hi,y
        sta v_dhi,x
        ldy v_vib,x
:       lsr v_dhi,x
        ror v_dlo,x
        dey
        bne :-
.elseif MUS_VIBRATO
        lda v_flo,x             ; the same, with 1/16 of the frequency as a semitone
        sta v_dlo,x
        lda v_fhi,x
        sta v_dhi,x
        lda v_vib,x
        beq run
        clc
        adc #4
        tay
:       lsr v_dhi,x
        ror v_dlo,x
        dey
        bne :-
.endif

run:
.if MUS_DRUMS
        lda v_drum,x
        beq tone
        ; a drum has the voice
        tay
dr3:    lda $FFFF,y
        bne vc_hit
        sta v_drum,x            ; over: the note comes back, without its first frame
.if MUS_FIRST
        sta v_atk,x
        sta v_atf,x
.endif
        lda #1
        sta v_new,x
        bne tone
vc_hit: sta tmp
        iny
        lda dr3+1
        sta vc_p+1
        lda dr3+2
        sta vc_p+2
vc_p:   lda $FFFF,y
        sta tmp2
        iny
        tya
        sta v_drum,x
.if MUS_HELD
        lda v_held,x
        bne vc_r
.endif
        ldy vreg,x
        lda #0
        sta SID,y
        lda #8
        sta SID+3,y
        lda tmp2
        sta SID+1,y
        lda tmp
        ora #1
        sta SID+4,y
        lda v_dnew,x
        beq vc_r
        lda v_dad,x             ; after the gate, see below
        sta SID+5,y
        lda v_dsr,x
        sta SID+6,y
        lda #0
        sta v_dnew,x
vc_r:   rts

ins:    lda $FFFF,y
        iny
        rts
.endif

tone:
.if MUS_ARP
        lda v_arp,x
        beq vc_vib
        clc                     ; arpeggio: one note of the chord per frame
        adc v_apos,x
        tay
arp:    lda $FFFF,y
        cmp #$80
        bne :+
        lda #0
        sta v_apos,x
        ldy v_arp,x
        jsr arpget
:       clc
        adc v_note,x
        tay
.if MUS_TABLE
        lda f_lo,y
        sta v_flo,x
        lda f_hi,y
        sta v_fhi,x
.else
        jsr freq
.endif
        inc v_apos,x
        lda v_apos,x
        and #3
        sta v_apos,x
        jmp vc_pulse
.endif
vc_vib:
.if MUS_VIBRATO
        lda v_vib,x
        beq vc_pulse
        lda v_vdel,x
        beq :+
        dec v_vdel,x
        jmp vc_pulse
:       inc v_vpos,x            ; up 2, down 4, up 2 frames
        lda v_vpos,x
        clc
        adc #1
        and #4
        beq vc_up
        sec
        lda v_flo,x
        sbc v_dlo,x
        sta v_flo,x
        lda v_fhi,x
        sbc v_dhi,x
        sta v_fhi,x
        jmp vc_pulse
vc_up:  clc
        lda v_flo,x
        adc v_dlo,x
        sta v_flo,x
        lda v_fhi,x
        adc v_dhi,x
        sta v_fhi,x
.endif
vc_pulse:
.if MUS_PULSE
        lda v_psw,x
        beq vc_out
        lda v_pdn,x
        bne vc_down
        clc
        lda v_plo,x
        adc v_psw,x
        sta v_plo,x
        bcc vc_out
        inc v_phi,x
        lda v_phi,x
        cmp #$0E
        bcc vc_out
        inc v_pdn,x
        bne vc_out
vc_down: sec
        lda v_plo,x
        sbc v_psw,x
        sta v_plo,x
        bcs vc_out
        dec v_phi,x
        lda v_phi,x
        cmp #2
        bcs vc_out
        dec v_pdn,x
.endif

vc_out:
.if MUS_HELD
        lda v_held,x
        beq :+
        rts
:
.endif
        ldy vreg,x
        lda v_plo,x
        sta SID+2,y
        lda v_phi,x
        sta SID+3,y
        lda v_flo,x
        sta SID,y
        lda v_new,x
        beq vc_old
.if MUS_FIRST
        lda v_atf,x             ; the first frame may have its own waveform and pitch
        bne :+
        lda v_fhi,x
:       sta SID+1,y
        lda v_ctrl,x
        and v_atk,x
        lsr                     ; only if the gate is open
        lda v_atk,x
        bcs :+
        lda v_ctrl,x
:
.else
        lda v_fhi,x
        sta SID+1,y
        lda v_ctrl,x
.endif
        sta SID+4,y             ; The gate first, then the envelope: with a long release set
        lda v_ad,x              ; before the gate opens, the chip can be 33 ms late.
        sta SID+5,y
        lda v_sr,x
        sta SID+6,y
        lda #0
        sta v_new,x
.if MUS_FIRST
        sta v_atk,x
        sta v_atf,x
.endif
        rts
vc_old: lda v_fhi,x
        sta SID+1,y
        lda v_ctrl,x
        sta SID+4,y
        rts

.if !MUS_TABLE
; the frequency of note y for voice x: that of the top octave, halved. Changes y
freq:   tya
        ldy #7
:       cmp #12
        bcc :+
        sbc #12
        dey
        bpl :-                  ; always
:       sty tmp
        tay
        cpy #11                 ; the 17th bit of B-7
        lda tophi,y
        sta v_fhi,x
        lda toplo,y
        ldy tmp
        beq :++
:       ror v_fhi,x
        ror
        clc
        dey
        bne :-
:       sta v_flo,x
        rts
.endif

.if !MUS_DRUMS
ins:    lda $FFFF,y
        iny
        rts
.endif
.if MUS_ARP
arpget: lda arp+1
        sta vc_a+1
        lda arp+2
        sta vc_a+2
vc_a:   lda $FFFF,y
        rts
.endif

.if MUS_DRUMS
        .segment SND_BSS
v_dad:  .res 3
v_dsr:  .res 3
v_dnew: .res 3
        .segment SND_CODE
.endif
