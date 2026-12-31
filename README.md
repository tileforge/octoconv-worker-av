# 🐙 OctoConv AV Worker

Transcode video, extract a soundtrack or save a still frame with FFmpeg. A
timestamp picks the frame to capture.

<p align="center">
  <picture>
    <source media="(max-width: 600px)" srcset="assets/readme/hero-mobile.svg">
    <img src="assets/readme/hero.svg" width="100%"
         alt="A video frame at 12 seconds becomes a still image.">
  </picture>
</p>

[Quick start](#quick-start) · [Formats](#formats-and-options) · [Worker setup](docs/worker.md) · [Manifest](schema/manifest-av-convert.json)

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

## Quick start

In an [OctoConv Standalone](https://github.com/tileforge/octoconv/blob/main/deploy/standalone/README.md) checkout, add `av` to
`COMPOSE_PROFILES` in `deploy/standalone/.env`. Keep any existing profiles.
Run `docker compose up -d --build` from `deploy/standalone`. The stack configures
the worker certificate and manifest. Use a Linux host or VM with Landlock.

Choose a video longer than 12 seconds and name it `clip.mp4`.

From the input directory, submit the job with Bash and curl. Use a client
key from [Standalone](https://github.com/tileforge/octoconv/blob/main/deploy/standalone/README.md#client-access).

```bash
API=http://127.0.0.1:8090
read -rs -p 'OctoConv API key ' OCTOCONV_API_KEY
printf 'Authorization: ApiKey %s\n' "$OCTOCONV_API_KEY" |
  curl -q --noproxy 127.0.0.1 -fsS "$API/v1/jobs" -H @- \
  -F operation=convert -F target=jpg \
  -F 'opts={"timecode":12}' \
  -F file=@clip.mp4
```

Use the returned `job_id` to [check the job](https://github.com/tileforge/octoconv/blob/main/docs/API.md) with the same key.

**Expected result** — A JPEG frame from the 12-second mark. Once the job is `done`, follow the signed
download link using your installation's trusted CA.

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

## Video storyboards

Enable the optional `av-storyboard` profile on a compatible Standalone Core.
It uses the same image as `av` and `av-render` with a separate
[manifest](schema/manifest-av-storyboard.json) and worker identity.
Check `operations.storyboard.av` in `GET /v1/formats`.

```sh
curl --fail-with-body -H "Authorization: ApiKey $OCTOCONV_API_KEY" \
  -F file=@clip.mp4 -F operation=storyboard -F target=webp \
  -F 'opts={"selection":"scene","columns":4,"rows":4,"width":1600,"timestamps":true}' \
  http://127.0.0.1:8090/v1/jobs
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
curl --fail-with-body -H "Authorization: ApiKey $OCTOCONV_API_KEY" \
  -F file=@clip.mp4 -F operation=optimize -F target=mp4 \
  http://127.0.0.1:8090/v1/jobs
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
