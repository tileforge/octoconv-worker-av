# 🐙 OctoConv AV Worker

Capture a still frame, extract audio or transcode a video with FFmpeg.
Separate profiles create storyboards and compress audio or video files.

<p align="center">
  <picture>
    <source media="(max-width: 600px)" srcset="assets/readme/hero-mobile.svg">
    <img src="assets/readme/hero.svg" width="100%"
         alt="A video frame at 12 seconds becomes a still image.">
  </picture>
</p>

[Quick start](#quick-start) · [Formats](#formats-and-options) · [Storyboards](#video-storyboards) · [Compression](#media-optimization) ·
[Worker setup](docs/worker.md) · [Manifest](schema/manifest-av-convert.json)

## Quick start

**Run the worker** on a Linux host or VM with Landlock.
From the root of a fresh [OctoConv Standalone](https://github.com/tileforge/octoconv/blob/main/deploy/standalone/README.md) checkout, run

```sh
./octoconv install --profiles av
```

**Existing installation.** Changing profiles can restart Core. During a
maintenance window, stop new submissions, [pause active roles](https://github.com/tileforge/octoconv/blob/main/deploy/standalone/README.md#pause-for-maintenance)
and wait for running jobs to finish. Add `av` to `COMPOSE_PROFILES`
in `deploy/standalone/.env`, keeping the profiles already enabled.
From `deploy/standalone`, run `(unset COMPOSE_PROFILES && docker compose up -d --build)`
so the shell does not override the saved list. Check worker sessions
and resume only the roles you paused.

**Capture a frame at 12 seconds.** Use an MP4 longer than 12 seconds named
`clip.mp4`. To create a sample in an empty directory with FFmpeg, run
`ffmpeg -f lavfi -i testsrc2=duration=15:size=640x360:rate=25 clip.mp4`.
Use Bash, curl 7.76+ and a [client key](https://github.com/tileforge/octoconv/blob/main/deploy/standalone/README.md#client-access).

```bash
# Use a trusted host. Before entering a key, check that Core owns the
# loopback port with docker compose ps core in deploy/standalone.
# Set API_PORT to the published port if it differs from 8090.
API="http://127.0.0.1:${API_PORT:-8090}"
read -rs -p 'OctoConv API key ' OCTOCONV_API_KEY
printf 'Authorization: ApiKey %s\n' "$OCTOCONV_API_KEY" |
  curl -q --noproxy 127.0.0.1 -sS --fail-with-body "$API/v1/jobs" -H @- \
  -F operation=convert -F target=jpg -F file=@clip.mp4 \
  -F 'opts={"timecode":12}'
```

Enter the `job_id` from the response to [check the job](https://github.com/tileforge/octoconv/blob/main/docs/API.md).

```bash
read -r -p 'Job ID ' JOB_ID
printf 'Authorization: ApiKey %s\n' "$OCTOCONV_API_KEY" |
  curl -q --noproxy 127.0.0.1 -sS --fail-with-body "$API/v1/jobs/$JOB_ID" -H @-
```

Repeat the status request while the job is `queued` or `active`. If it
fails, check `error_code`. When it is `done`, open `download_url` with the
[installation CA](https://github.com/tileforge/octoconv/blob/main/deploy/standalone/README.md#client-access).
Keep the signed link private and send the API key only to Core.

**Expected result** — A JPEG frame from the 12-second mark.

## Formats and options

| Input | Target | Options |
|---|---|---|
| MOV, AVI, MKV, WebM | MP4 | `codec` and `resolution_height` |
| MP4 | WebM | `resolution_height` |
| All five video formats | MP3, WAV, M4A | Extract audio |
| All five video formats | JPG, PNG, WebP | `timecode` in seconds |

The 35 pairs share a conversion manifest. MP4 codecs are `h264` and `hevc`.
Video height can be 480, 720 or 1080. Set `timecode` to `0` to request the
first frame explicitly. For speech recognition use the
[Audio worker](https://github.com/tileforge/octoconv-worker-audio).

For other operations, enable the matching profile in Standalone.

| Goal | Operation | Standalone profile |
|---|---|---|
| Make a 1280 × 1280 PNG preview | [`render`](schema/manifest-av-render.json) | `av-render` |
| Generate a contact sheet or timeline | [`storyboard`](#video-storyboards) | `av-storyboard` |
| Compress a file in its original format | [`optimize`](#media-optimization) | `av-optimize` |

The examples below reuse the API address and key from [Quick start](#quick-start).

## Video storyboards

Enable the optional `av-storyboard` profile on a compatible Standalone Core.
It uses the same image as `av` and `av-render` with a separate
[manifest](schema/manifest-av-storyboard.json) and worker identity.
Check `operations.storyboard.av.pairs` in `GET /v1/formats`.

```bash
printf 'Authorization: ApiKey %s\n' "$OCTOCONV_API_KEY" |
  curl -q --noproxy 127.0.0.1 -sS --fail-with-body "$API/v1/jobs" -H @- \
  -F file=@clip.mp4 -F operation=storyboard -F target=webp \
  -F 'opts={"selection":"scene","columns":4,"rows":4,"width":1600,"timestamps":true}'
```

The default `scene` mode chooses clear, distinct frames in chronological
order. The grid specifies the maximum size. Choose `interval` for regular
sampling or `auto` for one representative frame with no timestamp.
Use 1–6 rows and columns and a width of 640–2560 pixels. The worker pads
frames to fit and caps sheet height at 4096 pixels.

Choose `png` or `webp` for an image. With `target=json` the same selection
returns duration, frame times in milliseconds and tile rectangles for a
player. Each job has one primary output. Sampling uses up to eight frames
per second and at most 1440 samples across the video. Very short shots,
gradual transitions and low-contrast changes can be missed. A sampled time
may differ from the precise starting time of a scene.

## Media optimization

Enable the `av-optimize` profile on a compatible Standalone Core. Its
[manifest](schema/manifest-av-optimize.json) registers `octoconv.optimize.av`
version 1. Choose the input format as the target. Supported video containers
are MP4, MOV, MKV and WebM. Audio files can be MP3, M4A or OGG.

```bash
printf 'Authorization: ApiKey %s\n' "$OCTOCONV_API_KEY" |
  curl -q --noproxy 127.0.0.1 -sS --fail-with-body "$API/v1/jobs" -H @- \
  -F file=@clip.mp4 -F operation=optimize -F target=mp4
```

The default `lossless` mode repackages streams without re-encoding them.
Savings may be zero. If the validated result is the same size or larger,
the worker returns the exact original bytes.

For lossy compression, add `-F 'opts={"mode":"lossy","level":"balanced"}'`.
Only this mode accepts `level`. Choose `light`, `balanced` (default) or
`strong`. Stronger compression may reduce quality. Video keeps its
resolution and copies the audio and subtitle tracks. For audio files,
lossy mode re-encodes audio and copies cover art.

The worker checks tracks, chapters, metadata and attachments before
choosing a result. Unsupported layouts fail the job. See the
[worker limits](docs/worker.md#media-optimization).

## Run a worker

[Setup and runtime limits](docs/worker.md) cover local builds, manual mTLS
configuration and the engine dependencies. For a worker on another machine,
follow [remote enrollment](https://github.com/tileforge/octoconv/blob/main/deploy/standalone/REMOTE.md) with role `av`.

## Optional resource metrics

Set `OCTOCONV_WORKER_METRICS=1` inside a dedicated container with a private
cgroup v2 namespace to report CPU usage, memory and process uptime to Core.
100% CPU represents one logical CPU. Set `OCTOCONV_WORKER_VERSION` to an
optional build identifier. Unsupported counters are omitted. By default
the worker sends the original protocol v2 heartbeat.

## Development

From the repository root with [mise](https://mise.jdx.dev/), run

```sh
mise install
mise run build
mise run lint
mise run test
```

The worker binary goes into `bin/`. The tasks use Go's existing build,
vet and test commands.

Without mise, use Go 1.27.3 or later.

```bash
go build ./...
go vet ./...
go test ./...
```

## License

This repository does not specify a project license.
