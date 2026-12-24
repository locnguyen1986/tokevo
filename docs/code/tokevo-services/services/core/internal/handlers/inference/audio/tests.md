# tokevo-services/services/core/internal/handlers/inference/audio: tests

## duration_test.go

### `billedSeconds`

The seconds a provider decoding each fixture would bill. A bound below them would settle over the admitted ceiling. The chrome_mediarecorder files are synthetic tone mixes (no speech) muxed to reproduce a browser MediaRecorder capture's header quirks.

- `"chrome_mediarecorder.mp4":  12,`: fragmented MP4; its headers state 0.02 s
- `"chrome_mediarecorder.webm": 12,`: no Duration element: read from the blocks
- `"silence120.m4a":            120,`: ~1 kbit/s: under any bitrate floor

### `TestDurationBoundCoversWhatTheProviderBills`

- `require.LessOrEqual(t, bound, billed+3, name)`: Tight, too: within three seconds of the bill.

### `TestDurationBoundIsNotFooledByAHeaderStatingLess`

A container may state less audio than it carries; the provider bills what it decodes. Each forgery below states about one second over a file that carries 20 (or 12); the bound must still cover the seconds billed.

- `"speech20.m4a": func(b []byte) {`: MP4: every mvhd/mdhd duration rewritten to one tick, and every stts delta to one tick.
- `"speech20_frag.mp4": func(b []byte) {`: Fragmented MP4: every fragment's base decode time rewritten to 0 and every run's sample durations to one tick.
- `for i := bytes.Index(b, []byte("trun")); i >= 0; {`: Each run's per-sample durations, when it states them.
- `"silence120_dtx.ogg": func(b []byte) {`: Ogg: every page's granule position rewritten to one second.
- `"speech20.flac": func(b []byte) {`: FLAC: STREAMINFO's total samples rewritten to one second.
- `raw := append([]byte(nil), fixture(t, "speech20.webm")...)`: WebM: Segment/Info/Duration (ffmpeg writes an 8-byte float, in milliseconds at the default timecode scale) rewritten to 1 s.

### `ebml`

ebml encodes one element with a 1-byte-class size (or 8 bytes when large).

### `lacedWebM`

lacedWebM is a WebM whose one block, at timecode 0, laces frames Opus frames of 20 ms each with lacing (1 Xiph, 2 fixed, 3 EBML).

- `frame := []byte{19 << 3, 0, 0, 0}`: CELT, 20 ms, one frame per packet

### `TestWebMDurationReadsLacedFrames`

Frames laced into one block carry audio past the block's timecode; each lacing scheme is read, so five seconds packed into a block at 0 s bound five seconds, not one.

### `TestWebMDurationAddsUpBlocksThatShareATimecode`

Blocks can share a timecode and the decoder plays them all: ten blocks at 0 s, each carrying 1 s of Opus, bound ten seconds, not one.

- `one := lacedWebM(50, 1)`: one block: 50 x 20 ms at timecode 0
- `cluster := one[i:]`: The cluster is the file's last element: append nine more copies of its SimpleBlock inside a fresh cluster each.

### `TestMP4DurationCountsRunsThatStateNoDurations`

A fragmented MP4 whose runs state no sample durations, with no default either, is still bounded by its sample count.

### `TestWAVDurationTrustsOnlyAConsistentUncompressedHeader`

A WAV is trusted only for an uncompressed format whose fields agree: a self-consistent header with a huge block, or a compressed format tag, would state seconds for hours of audio.

- `binary.LittleEndian.PutUint32(huge[28:32], 48000*65535)`: byte rate = rate x block
- `short := append([]byte(nil), pcm...)`: A data chunk stating fewer bytes than follow does not shorten it.

### `TestMP4DurationSurvivesHostileSizesAndOffsets`

Sizes and offsets in a file are untrusted: a box declaring a 64-bit size near 2^64, or a fragment whose data base is near MaxInt64, must not wrap an offset into a slice panic.

- `tfhd := make([]byte, 16)`: A fragment whose tfhd base_data_offset is near MaxInt64.
- `binary.BigEndian.PutUint32(tfhd[0:4], 0x01)`: base-data-offset present

### `TestFLACDurationUsesEachFramesSampleRate`

A FLAC frame's own sample rate is what decoders follow: a STREAMINFO forged to state a far higher rate does not shrink the bound.

### `TestMP4OpusRunsShareOneWorkBudget`

Track runs that all claim the same bytes of the file cost one pass over it between them, not one pass each. The samples past that count at the longest frame, so the bound is still an upper bound.

## request_test.go

### `TestDurationBound`

- `pcm := append(wavHeader(16000, 1, 16), make([]byte, 2*16000*2400/1000)...)`: 2\.4 s of 16 kHz mono PCM: upstream bills 3 s, the bound is 4.
- `bad := append([]byte(nil), pcm...)`: A header whose byte rate does not follow from its frame states nothing.
- `require.Zero(t, durationBound([]byte("ID3 not really")))`: Not audio at all: no bound.

### `TestParseTranscriptionForm`

- `require.EqualValues(t, 2, durationBound(req.File))`: 1 s of audio, plus one

### `TestRealtimeOnlyModels`

Realtime-only transcription models are refused on the file endpoint, where OpenAI answers them 404 "Invalid URL".
