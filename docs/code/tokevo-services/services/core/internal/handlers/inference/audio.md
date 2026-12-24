# tokevo-services/services/core/internal/handlers/inference/audio

## duration.go

### `audioDuration`

audioDuration reads the duration, in seconds, that a file's container states, for each container OpenAI's transcription endpoint accepts (wav, flac, mp3/mpeg/mpga, mp4/m4a, ogg, webm). ok is false when the file is none of them or its container cannot be read; the caller then has no bound.

No bitrate floor stands in for a duration: a silent stretch under Opus DTX or AAC compresses far below any codec's nominal minimum (an hour of AAC silence is 0.5 kbit/s), so a size-derived bound under-admits exactly the long, quiet recordings a call transcript is made of.

### `wavDuration`

wavDuration is the data's bytes over the byte rate, trusted only for an uncompressed format (PCM, IEEE float, G.711 A-law or µ-law, or an extensible header naming PCM or float) whose fields agree: a block that is the channels times the sample size, and a byte rate that is the sample rate times the block. A compressed or inconsistent header states nothing a decoder is bound by. The data runs to the end of the file whatever its chunk states, since a decoder may play it all.

- `format = 0`: extensible: the subformat GUID's first two bytes

### `flacDuration`

flacDuration is the larger of STREAMINFO's total samples over its rate and the frames actually present, each at its own header's sample rate (which decoders follow): STREAMINFO can state less audio, or a higher rate, than the frames carry, and the provider bills what it decodes.

- `if len(b) < 8+18 || b[4]&0x7F != 0 {`: The STREAMINFO block is first: 4-byte block header, then sample rate (20 bits) and total samples (36 bits) at bytes 10..17 of its body.
- `off := 4`: Frames start after the last metadata block.

### `flacRates`

flacRates are the sample rates a FLAC frame header's 4-bit code names (RFC 9639 §9.1.2); 0 defers to STREAMINFO, 12–14 are stored in the header.

### `flacFrameSeconds`

flacFrameSeconds sums the durations of the FLAC frames from off — each frame's block size over its own sample rate — found by their sync code and accepted only when their header CRC-8 holds. A false match inside audio data can only add.

- `ones := 0`: The UTF-8 coded frame or sample number: one byte, or as many as its first byte's leading ones (two to seven).

### `crc8`

crc8 is FLAC's frame-header CRC (polynomial x^8 + x^2 + x + 1).

### `oggDuration`

oggDuration is the larger of the last page's granule position and the duration of the packets actually present, at the stream's rate: Opus packets state their own duration in their TOC byte; a Vorbis packet lasts at most half its long block. A granule can state less audio than the file carries, and the provider bills what it decodes. Ogg FLAC, whose packets core does not read, is not bounded.

- `headers = 3`: Vorbis: identification, comment, setup

### `oggPackets`

oggPackets walks the pages of the logical stream serial in order and calls each with the first bytes (up to two) of every packet that starts there.

### `opusPacketSamples`

opusPacketSamples is an Opus packet's duration at 48 kHz, from its TOC byte (RFC 6716 §3.1).

- `return frame * 48`: at most 48 frames, 120 ms in all

### `mp4Track`

mp4Track is what mp4Duration gathers about one track.

### `mp4Track.audio`

- `audio   bool`: its handler is 'soun' (or it names none)

### `mp4Track.frame`

- `frame   float64`: seconds one sample (codec frame) decodes to, at most

### `mp4Track.stts`

- `stts    uint64`: the sample table's total duration, in scale

### `mp4Track.runs`

- `runs    uint64`: the fragments' run durations added up, in scale

### `mp4Track.runEnd`

- `runEnd  uint64`: the furthest fragment end, in scale

### `mp4Track.samples`

- `samples uint64`: samples in the sample table and every fragment run

### `mp4Track.opus`

- `opus    bool`: the codec is Opus: a sample states its own duration

### `mp4Track.opusRead`

opusRead counts the samples whose Opus TOC was read; opusSamples is the 48 kHz samples they decode to.

### `mp4Track.defaultSize`

- `defaultSize uint64`: the traf's tfhd default sample size

### `mp4Duration`

mp4Duration is the longest of the movie header's and each track's media header's duration and, for each audio track, the longest of what its samples add up to: the sample table (stts), the fragment runs (summed, and the furthest run end — a fragmented file is what a browser's MediaRecorder writes, whose headers state almost nothing) and its sample count times the most audio one codec frame decodes to. Timing boxes can state less audio than the samples carry; the decoder plays every sample.

- `defaults := map[uint32]uint64{}`: track id -> trex default sample duration
- `var track uint32`: the trak or traf being read
- `var fragDefault, fragBase uint64`: the traf's tfhd default and tfdt base
- `var moofStart, dataBase int`: where the moof starts; its runs' data base
- `sampleBytes := uint64(len(b))`: The sample bytes the runs may still place in the file. Runs that share bytes would otherwise make the work the number of runs times the size of the file; a sample past the budget counts at the longest frame.
- `if size < header || size > uint64(len(buf)-off) {`: size is untrusted: compare it with what is left, never add it to an offset (a 64-bit size near 2^64 would wrap).
- `t.samples += uint64(binary.BigEndian.Uint32(body[4:8]))`: The run's samples count whether or not it states their durations: they are what bounds a file whose timing boxes say little.
- `unread := t.samples - min(t.opusRead, t.samples)`: An Opus sample read decodes to what its TOC states; the rest count at the codec's longest frame.

### `mp4FrameSeconds`

mp4FrameSeconds is the most audio one sample of an stsd's first audio sample entry decodes to: the codec's frame length over the entry's sample rate (8 kHz, the longest, when the rate cannot be read).

- `if len(stsd) < 8+36 {`: version/flags, entry count, then the entry: size, format, 6 reserved, data reference index, version, revision, vendor, channels, sample size, compression id, packet size, sample rate (16.16).
- `rate = 8000`: a QuickTime v2 entry keeps its rate elsewhere

### `trunOpusSamples`

trunOpusSamples reads the Opus TOC of every sample a track run places in the file — at the run's data offset from base, one after another by their sizes (or defaultSize) — and answers how many it read and the 48 kHz samples they decode to. It takes each sample's size from budget and stops when the budget runs out.

- `if size == 0 || pos < 0 || pos >= len(b) || size > uint64(len(b)-pos) || size > *budget { //nolint:gosec //...`: pos and size come from the file: check them against what is left without adding them, which could overflow.

### `trunEnd`

trunEnd is the decode time just after a track run: base plus each sample's duration (or the fragment's default for each).

### `fullBoxDuration`

fullBoxDuration reads timescale and duration from an mvhd or mdhd body.

### `webmDuration`

webmDuration is the largest of Segment/Info/Duration (when the muxer wrote one; a browser MediaRecorder writes none), the end of the audio the blocks carry — each block's time (cluster timecode plus its own offset) plus the duration of every frame laced into it, an Opus frame's from its TOC byte, any other codec's at maxFrameSeconds — and, per track, those frame durations added up. A Duration, or a block's timecode, can state less audio than the blocks carry.

- `sums := map[uint64]float64{}`: track number -> the audio its blocks carry
- `opus := map[uint64]bool{}`: track number -> its codec is Opus
- `off = body`: descend into the master element
- `best := max(duration, end)`: Blocks can share or overlap timecodes, and the decoder plays them all: what each track's frames add up to bounds it too.

### `maxFrameSeconds`

maxFrameSeconds bounds a frame of a codec whose frames core does not read: Vorbis's largest block (8192 samples) yields at most 4096 samples, half a second at 8 kHz.

### `webmBlock`

webmBlock reads a SimpleBlock or Block: its track, its timecode relative to the cluster (in ticks) and the seconds of audio its frames carry, through any Xiph, fixed-size or EBML lacing.

- `var laced [255]int`: on the stack: a file can hold millions of blocks
- `case 1:`: Xiph: each size as a run of 255s plus a final byte
- `case 3:`: EBML: the first size, then signed differences

### `ebmlSize`

ebmlSize reads an element size; unknown is the all-ones "size unknown" that a live muxer writes on Segment and Cluster.

### `mp3Duration`

mp3Duration walks every MPEG audio frame after any ID3v2 tag and sums their samples, so VBR files are exact. It needs a run of consistent frames to accept the file as MPEG audio at all.

- `off++`: leading junk before the first frame
- `off++`: resynchronise after a damaged frame

### `mpegBitrates`

- `mpegBitrates = [2][3][16]int{`: [MPEG-1, MPEG-2/2.5][layer I, II, III], kbit/s

### `mpegFrame`

mpegFrame decodes one MPEG audio frame header: its length in bytes, its sample count and its sample rate, or zeros when h is not a header.

## handler.go

Package audio serves the OpenAI Audio transcription API (POST /v1/audio/transcriptions) as a passthrough dialect.

The multipart form is forwarded byte-for-byte to the catalog provider of the requested model, with two edits: `model` becomes the provider's own id, and a `text` response format is asked of upstream as `json` — the only format that carries usage — and rendered back as text for the client. srt and vtt carry no usage either and are refused; the duration-billed models this route serves (gpt-transcribe) do not offer them.

Billing is per second of audio: admission prices per_1k_audio_input_seconds for an upper bound on the upload's duration (billingceiling DialectTranscription), and settlement rates the seconds upstream reports.

### `usageSource`

usageSource is the token_usage `source` of a transcription row.

### `Handler`

Handler forwards transcription requests.

### `NewHandler`

NewHandler is the DI constructor.

### `Handler.Transcribe`

- `case "", "json", "text":`: json and text only: srt and vtt carry no usage, and gpt-transcribe refuses verbose_json and diarized_json (verified live 2026-11-03).
- `if guardrailhook.UnscreenedVoiceRefused(c, capturehook.OrgOf(c, limitSubject.OrganizationID)) {`: The audio goes to the provider as recorded: a guardrail policy cannot screen it, so it is refused unless the policy allows unscreened voice.

### `realtimeOnly`

realtimeOnly reports whether an upstream model id is one OpenAI serves only over Realtime (gpt-live-transcribe, gpt-realtime-whisper, the gpt-realtime voice models): its file endpoint answers 404 "Invalid URL", so the request is refused here with a usable message instead (verified live 2026-11-03).

### `textFilter`

textFilter renders upstream's JSON transcription as OpenAI's `text` format: the transcript and a newline, text/plain.

### `unboundedReason`

unboundedReason is why a transcription has no duration bound, or "".

### `promptScreen`

promptScreen shows guardrails the form's prompt as the JSON object the screen reads, and splices a masked prompt back into the form.

## request.go

### `maxTextField`

maxTextField bounds one text part of the form.

### `maxFileBytes`

maxFileBytes is OpenAI's 25 MB upload limit, with room for a part header.

### `transcriptionRequest`

transcriptionRequest is what bounds and routes a transcription: the form's model, response format and stream flag, the prompt (for guardrails), and an upper bound on the audio's duration.

### `transcriptionRequest.File`

File is the audio. Reading its duration costs time in proportion to its size, so the handler does that only once the request is known to be servable.

### `parseTranscriptionForm`

parseTranscriptionForm reads OpenAI's multipart transcription form with the Content-Type boundary. The body is not re-encoded; this only reads it.

- `if seen["model"] > 1 || seen["response_format"] > 1 || seen["prompt"] > 1 || seen["stream"] > 1 {`: Each of these decides how the request is routed, rendered or metered; a provider reading the first copy and core the last would disagree.

### `durationBound`

durationBound is an upper bound, in whole seconds, on the audio in file: its container's duration rounded up, plus a second for the provider's own rounding. Zero means the duration could not be read.

## route.go

### `Route`

Route registers the Audio API routes.

### `NewRoute`

NewRoute is the DI constructor.

### `Route.RegisterRouter`

RegisterRouter registers the audio routes. AuthzAuthOnly + ScopeNone, as for the other inference dialects; the gateway's inference key class covers /v1/audio. Speech (POST /v1/audio/speech) is read by a Realtime model and served by handlers/inference/realtime; translations are not served (OpenAI retires whisper-1 translations on 2027-02-26 and they report no usage).
