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

`ffmpeg` and `ffprobe` must be on `PATH`. Render also uses ffmpeg. `AV_THREADS`
overrides the thread count passed to `ffmpeg`. The default engine budget is 753s
(`AV_ENGINE_TIMEOUT`). Landlock confines both programs to the job directory.
`AV_SANDBOX_DISABLED=true` turns that off. A sandbox setup failure exits 78.

## Preview support

The separate [render manifest](../schema/manifest-av-render.json) describes
`octoconv.render.av` for MP4, MOV, AVI, MKV, WEBM to PNG.
FFmpeg extracts a frame.
The Standalone `av` profile provisions conversion only. Check Core support
before registering a renderer. The protocol renderer uses a 1280-pixel square.
Direct converter tests can set `size` from 256 to 2048.

## Manual configuration

The worker account needs write access to `/var/tmp` for the startup
sandbox check. The worker creates a test directory there before connecting
to Core. On Landlock ABI 1 and 2, the kernel cannot restrict file
truncation. Use filesystem permissions to protect files outside the job
directory from modification by the worker account.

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
