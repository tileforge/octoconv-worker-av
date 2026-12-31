# Run the AV worker

[Overview](../README.md) · [Standalone](https://github.com/tileforge/octoconv/blob/main/deploy/standalone/README.md) · [Remote enrollment](https://github.com/tileforge/octoconv/blob/main/deploy/standalone/REMOTE.md)

## Installation

In an [OctoConv Standalone](https://github.com/tileforge/octoconv/blob/main/deploy/standalone/README.md) checkout, add `av` to
`COMPOSE_PROFILES` in `deploy/standalone/.env`. Keep any existing profiles.
Run `docker compose up -d --build` from `deploy/standalone`. The stack configures
the worker certificate and manifest. Use a Linux host or VM with Landlock.

For a remote instance, select `av` in `REMOTE_WORKERS` and use
`octoconv worker token create --type av` on the issuer. Follow the linked
enrollment guide for fingerprint verification, key renewal and revocation.

## Build from source

To build this worker separately, switch to the root of the
`octoconv-worker-av` checkout. Use its [Dockerfile](../Dockerfile).

```bash
docker build -t octoconv-av-worker .
```

The [manifest](../schema/manifest-av-convert.json) declares `octoconv.convert.av`
version 1. Core must approve it before the worker can receive jobs.

## Runtime requirements

If sandbox initialization or the startup check fails, the worker exits
with status 1. Status 78 belongs to the per-job helper when sandbox setup
fails before it launches the engine.

`ffmpeg` and `ffprobe` must be on `PATH`. Render also uses ffmpeg. `AV_THREADS`
overrides the thread count passed to `ffmpeg`. The default engine budget is 753s
(`AV_ENGINE_TIMEOUT`). Landlock confines both programs to the job directory.
`AV_SANDBOX_DISABLED=true` turns that off.

## Preview support

The separate [render manifest](../schema/manifest-av-render.json) describes
`octoconv.render.av` for MP4, MOV, AVI, MKV, WEBM to PNG.
FFmpeg extracts a frame.
The Standalone `av` profile provisions conversion only. Check Core support
before registering a renderer. The protocol renderer uses a 1280-pixel square.
Direct converter tests can set `size` from 256 to 2048.

## Manual configuration

Use direct file access (`WORKER_FILE_ACCESS=direct` on Core). Provide
signed HTTPS links that work without redirects. File downloads and uploads
carry no session or attempt token, so a gateway that requires those tokens
cannot serve this worker.

The worker needs a writable job directory under `TMPDIR` or, by default,
`/tmp`.

Only sandboxed startup requires the worker account to create a test
directory in `/var/tmp`. This check runs before the connection to Core.

With the sandbox enabled, Landlock ABI 1 and 2 cannot restrict file
truncation. In every mode, use filesystem permissions to protect files
outside the job directory from modification by the worker account.

Run the commands below from the `octoconv-worker-av` root with Go 1.27.3 or later.
Use one approved worker UUID and one matching manifest per process.
Mount credentials read-only. The certificate's worker UUID must match
the approved identity, and the manifest must match the approved bytes.

```bash
go build -o ./bin/av-worker ./cmd/av-worker
export AV_PROTOCOL_CORE_URL='https://workers.example.org:8443'
export AV_PROTOCOL_CLIENT_CERT=/identity/public.crt
export AV_PROTOCOL_CLIENT_KEY=/identity/private.key
export AV_PROTOCOL_CLIENT_CA=/identity/ca.crt
export AV_PROTOCOL_WORKER_ID="$(cat /identity/worker.id)"
export AV_PROTOCOL_MANIFEST_PATH=schema/manifest-av-convert.json
./bin/av-worker
```

Replace the example Core hostname with your installation's DNS name.
Leave `AV_WORKER_CONCURRENCY` unset or set it to `1`.
The worker refuses to start with `DATABASE_URL` or `REDIS_ADDR` set.
It pulls one job at a time over [Worker Protocol v2](https://github.com/tileforge/octoconv/blob/main/docs/WORKER-PROTOCOL.md).
The route prefix remains `/worker/v1/`.

## Automatic previews

With a compatible Core, include a multipart field named `preview` when
submitting a conversion. For example, `{"enabled":true,"sizes":[128,512,1280],"format":"webp"}`
requests three square stills from the original input. The feature is off
by default. The conversion worker uses its local renderer and the same
job directory. No separate render profile is required for these files.
Read `outputs` by role. Missing previews do not replace the primary result.

For an additional silent animated WebP, set `animated` to true inside
that field. The clip covers up to two seconds around the selected frame.
The preview renderer tries 10%, 25%, 50%, 75% and 90% of the video.
Sampling stops after eight seconds or a third of the remaining budget,
whichever comes first. Only the completed candidates are scored.
It scores contrast, detail and sharpness before scaling and padding. When
no candidate qualifies it falls back to one second or half the duration,
whichever is earlier. Explicit conversion timecodes are unchanged.

## Media optimization

Use the same worker image with a separate worker identity and the
[optimization manifest](../schema/manifest-av-optimize.json). Only one
source and one primary output are accepted. The worker streams transfers
through a private job directory. Allow space for the input, a candidate
output and any extracted Matroska covers. Each media file is limited to
2 GiB. Core can enforce lower upload and final output limits.

Media must have a known positive duration of at most four hours. The
worker accepts one playable video track in video files and at least one
audio track in audio files. Attached pictures are separate from playable
video. The source height limit is 4320 pixels. Lossy video is limited to
1920 × 1080 pixels and uses H.264 for MP4, MOV and MKV, or VP9 for WebM.
Use lossless mode for transparent video. Lossy mode rejects video with
an alpha channel, an alpha-mode tag set to 1, or an unknown pixel format.
These checks apply to playable video only. The worker copies cover art
with transparency in either mode.

Lossy audio uses MP3 for MP3 and AAC for M4A. OGG supports Opus and Vorbis
and keeps the original codec family.

Both files undergo a 15-second FFprobe pass with a 64-stream limit.
The worker compares track order, language, dispositions, dimensions,
duration, chapter titles and timing, and metadata exposed by FFprobe.
It also compares packet hashes for copied tracks and covers, and data
hashes for Matroska attachments. Muxer-generated tags can change.
The worker rejects layouts it cannot retain, including OGG with embedded
covers and unsupported data tracks. Processing errors and cancellation
never select the source as a fallback.

With the FFmpeg encoders from the production image installed, run the
real media tests with `go test -tags=integration -count=1 ./...`. On a
Linux host with Landlock, set `AV_TEST_HELPER` to the absolute path to the
built AV worker to exercise the optimizer through its sandbox helper.
