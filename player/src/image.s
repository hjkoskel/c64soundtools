; image.s - a player at $1000 for .sid files; the data follows right after it.
        .import __BSS_RUN__, __BSS_SIZE__
        .segment "HEAD"
        jmp init
        jmp play
        .segment "CODE"
.ifdef DIGI_IMAGE
        .import snd_init, digi_bank, digi_play
init:   pha
        jsr snd_init
        lda #<data
        ldx #>data
        jsr digi_bank
        pla
        jsr digi_play
        cli
play:   rts
.else
SND_MUSIC = MUSIC_IMAGE
SND_SFX = 1 - MUSIC_IMAGE
SFX_VOICES = 1
init:   pha
        jsr snd_init
        lda #<data
        ldx #>data
.if MUSIC_IMAGE
        jsr mus_bank
        pla
        jmp mus_play
.else
        jsr sfx_bank
        pla
        jmp sfx_play
.endif
play:   jmp snd_frame
        .include "snd.s"
.endif
        .segment "TAIL"
data:
