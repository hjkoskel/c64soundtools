/* Copyright (c) 2026 Henri Koskela
   SPDX-License-Identifier: MIT */
/* snd.h - the players made for c64snd's data, for cc65. The data and its numbers are in the header
   that c64snd writes (sound.h). */
#ifndef SND_H
#define SND_H

void snd_init(void);                             /* silence; finds PAL/NTSC and the SID version */
void snd_frame(void);                            /* once per frame */
extern unsigned char snd_ntsc, snd_8580;

void __fastcall__ mus_bank(const void *tunes);   /* snd_music */
void __fastcall__ mus_play(unsigned char tune);  /* TUNE_... */
void mus_stop(void);
extern unsigned char mus_playing;                /* 0 after a tune that does not loop */
void __fastcall__ mus_volume(unsigned char v);   /* 0 to 15 */

void __fastcall__ sfx_bank(const void *effects); /* snd_effects */
void __fastcall__ sfx_play(unsigned char effect);/* SFX_... */
void sfx_stop(void);

/* digi.s; snd.s must be assembled with SND_DIGI = 1 */
void __fastcall__ digi_bank(const void *samples);/* snd_samples */
void __fastcall__ digi_play(unsigned char clip); /* CLIP_... */
void digi_stop(void);
extern unsigned char digi_busy;                  /* 0 when the clip is over */

#endif
