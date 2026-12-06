These fixtures contain the same generated 440 Hz tone for half a second,
sampled at 44,100 Hz. The mono signed 16-bit WAV was generated with
`round(8192 * sin(2 * pi * 440 * i / 44100))` for sample indices 0–22,049.
FFmpeg encoded it with `-c:a flac -metadata_header_padding 0`,
`-c:a libvorbis`, and `-c:a libmp3lame -b:a 64k`, respectively.

The same WAV was encoded with `-c:a aac -profile:a aac_low -b:a 64k`.
`tone.aac` uses `-f adts` and retains the AAC priming and padding.
`tone.m4a` uses `-movflags +faststart` and has an edit and exact sample
timing to present the original 22,050 samples.
