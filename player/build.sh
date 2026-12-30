#!/bin/sh
# Assembles the players that are embedded in the Go library. Needs cc65.
set -e
cd "$(dirname "$0")/src"
T=$(mktemp -d)
ca65 -D MUSIC_IMAGE=1 image.s -o "$T/m.o"
ld65 -C image.cfg "$T/m.o" -o ../bin/music.bin
ca65 -D MUSIC_IMAGE=0 image.s -o "$T/s.o"
ld65 -C image.cfg "$T/s.o" -o ../bin/sfx.bin
ca65 -D DIGI_IMAGE=1 image.s -o "$T/d.o"
ca65 -D SND_MUSIC=0 -D SND_SFX=0 snd.s -o "$T/d1.o"
ca65 digi.s -o "$T/d2.o"
ld65 -C image.cfg "$T/d.o" "$T/d1.o" "$T/d2.o" -o ../bin/digi.bin
# code sizes for the documentation
for d in "1 0" "0 1" "1 1"; do
  set -- $d
  ca65 -D SND_MUSIC=$1 -D SND_SFX=$2 snd.s -o "$T/x.o"
  echo "music=$1 effects=$2: $(od65 --dump-segsize "$T/x.o" | awk '/CODE|RODATA/{c+=$2}/BSS/{b=$2}END{print c" bytes of code and tables, "b" of variables"}')"
done
echo "samples: $(od65 --dump-segsize "$T/d2.o" | awk '/CODE|RODATA/{c+=$2}/BSS/{b=$2}END{print c" bytes of code, "b" of variables"}')"
rm -r "$T"
