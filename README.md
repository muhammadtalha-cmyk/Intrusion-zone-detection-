# IntrusionGuard (Zone Intrusion Detection)

A standalone, CPU-first, multi-camera person-intrusion monitoring system. **Go** owns capture orchestration, tracking, zone decisions, continuous recording, SQLite persistence, authentication, and the embedded web dashboard. **Python** runs only the local MediaPipe person detector.

> For detailed platform-specific terminal instructions (Linux, macOS, Windows PowerShell), see [RUN.md](RUN.md). For test coverage and environment notes, see [TEST_RESULTS.md](TEST_RESULTS.md).

---

## Features

- **Multi-Camera RTSP/RTSPS & File Ingestion:** Literal-IP RTSP/RTSPS streams (TCP/UDP) and optional local video file sources (`ALLOW_FILE_SOURCES=true`).
- **CPU-First Person Detection:** Bundled MediaPipe `efficientdet_lite0.tflite` person-only detector with a simple HTTP `/detect` contract (swappable with YOLO/ONNX).
- **Polygon Intrusion & Ignore Zones:** Interactive canvas editor for drawing/dragging multi-point intrusion and exclusion polygons with live hot-reloading (zone edits apply on the next frame without restarting capture).
- **Configurable Confirmation & Schedules:** Confirm intrusions via consecutive detection frames **or** accumulated dwell time, with per-zone confidence/area/aspect filters, cooldowns, and IANA timezone schedules.
- **Independent Stream-Copy Recording:** Continuous rolling MKV segments (`ffmpeg -c copy`) per camera; confirmed/candidate events pin overlapping segments and stitch full-frame MP4 clips with pre-roll and post-roll.
- **Event History & Management:** Live SSE alarm banner, full-frame thumbnails, in-browser video playback, MP4 download, admin acknowledgement, and event + media deletion (`DELETE /api/events/{id}`).
- **Security & Auth:** Bcrypt-hashed passwords, HttpOnly `SameSite=Strict` sessions, role-based access (`admin` and read-only `viewer`), AES-GCM encrypted RTSP credentials in SQLite, and CSRF/Origin protection.

---

## Prerequisites

- **Go** 1.22+ (`CGO_ENABLED=0`; dependencies are vendored in `vendor/`)
- **Python** 3.9–3.12 (recommended: **3.12**; MediaPipe 0.10.21 does not support 3.13+)
- **ffmpeg** and **ffprobe** on `PATH` (with `libx264` if generating the demo video)

---

## Quick Start

### 1. Clone & Install Dependencies

```bash
git clone https://github.com/muhammadtalha-cmyk/Intrusion-zone-detection-.git
cd Intrusion-zone-detection-
chmod +x scripts/*.sh

# Create Python virtual environment for the MediaPipe detector
python3 -m venv .venv
.venv/bin/python -m pip install --upgrade pip
.venv/bin/python -m pip install -r detector/requirements.txt

# Build the Go binary (offline-safe via -mod=vendor)
./scripts/build.sh
```

### 2. Run Hardware-Free Demo (No Camera Needed)

```bash
./scripts/demo.sh
```

Open **http://127.0.0.1:8080** and sign in with:
- **Username:** `admin`
- **Password:** `Demo-Change-Me-123!`

### 3. Run in Production (Real RTSP Cameras)

1. Copy the example config and set a strong `admin_password` (12–72 bytes):
   ```bash
   cp config.example.json config.json
   ```
   Edit `config.json` (or export `ADMIN_PASSWORD` in your shell).

2. Start both the MediaPipe detector and the Go server together:
   ```bash
   ./scripts/run.sh -config config.json
   ```
   *(If `config.json` is in the project root, `./scripts/run.sh` automatically loads `-config config.json`.)*

3. Open **http://127.0.0.1:8080**, sign in as `admin`, go to **Cameras & zones → + Add camera**, enter your literal-IP RTSP URL (e.g., `rtsp://user:password@192.168.1.50:554/stream1`), click **Test saved stream**, and draw your detection zones.

---

## Architecture

```mermaid
flowchart TD
    C[Camera stream] --> D[ffmpeg full-frame decode]
    C --> R[ffmpeg original-video stream copy]
    D --> Q[Latest-frame buffer]
    Q --> P[Person detector interface]
    P --> T[IoU and centroid tracker]
    T --> Z[Zones and per-track state]
    Z --> DB[SQLite events]
    R --> S[Rolling disk segments]
    Z --> E[Event segment pinning]
    S --> E
    E --> V[Stream-copy event clip]
    DB --> A[Authenticated REST and SSE]
    V --> A
    A --> W[Embedded dashboard]
```

One Go process, one local detector process, and **two ffmpeg processes per enabled camera**. Detection uses a bounded latest-frame buffer; slow inference drops stale analysis frames rather than accumulating latency. Recording is a separate process and never waits for inference. Camera edits restart only that camera. Zone edits are read on the next processing tick and do not restart either ffmpeg process.

---

## Event Semantics & Recording

Each `(camera, zone, tracked person)` has its own state:

1. **Idle:** No eligible detection in the intrusion polygon.
2. **Candidate:** Confidence, normalized area, and pixel-corrected aspect ratio pass; the selected reference (`foot`, `center`, or `any-overlap`) intersects the polygon and no active `ignore` zone matches. Evidence and a full-frame thumbnail are persisted immediately without triggering the alarm.
3. **Confirmed:** Either `confirm_frames` consecutive observations **OR** `dwell_seconds` accumulated observed presence is reached. Set either to `0` to disable that criterion (at least one must remain enabled).
4. **Cooldown:** After absence longer than `dropout_seconds`, the episode ends, post-roll is collected, and repeat alarms for the same retained track and zone are suppressed until the track leaves.

The red camera/global alarm persists for **any unacknowledged confirmed event**, even after the person leaves. Acknowledging an event clears the alarm banner while preserving the thumbnail, clip, and metadata; admins can permanently delete events and their media from **Event history**.

### Recording Behavior
- Original **video** is copied to MKV rolling segments (`-c copy`, audio omitted). Completed overlapping segments are pinned into an event spool using hard links (with copy fallback) and stitched into an MP4 clip (`-c copy`, no re-encoding or cropping).
- Configure your camera GOP/keyframe interval to ~1–2 seconds for predictable pre/post-roll and clip latency.
- **H.264** source video is recommended for universal in-browser `<video>` playback. H.265/HEVC clips record and download cleanly, though browser playback support varies by platform.

---

## Configuration & Deployment

`config.example.json` documents the full server configuration. Environment variables override JSON values (`.env.example` is provided as a reference and is **not** auto-sourced).

| JSON key | Environment override | Default / meaning |
|---|---|---|
| `listen` | `LISTEN` | `127.0.0.1:8080`; set `0.0.0.0:8080` behind a firewall/reverse proxy for LAN access |
| `data_dir` | `DATA_DIR` | `data`; SQLite DB, `credential.key`, segments, clips, thumbnails, spool |
| `detector_type` | `DETECTOR_TYPE` | `mediapipe` or `mock` |
| `detector_url` | `DETECTOR_URL` | `http://127.0.0.1:8765` |
| `ffmpeg` | `FFMPEG` | `ffmpeg` executable or absolute path |
| `admin_user` | `ADMIN_USER` | `admin` (bootstrapped only when no admin exists) |
| `admin_password` | `ADMIN_PASSWORD` | Required on first non-demo run (12–72 bytes) |
| `allow_file_sources` | `ALLOW_FILE_SOURCES` | `false`; allow absolute regular-file paths for local testing |
| `allow_private_networks` | `ALLOW_PRIVATE_NETWORKS` | `true`; allow private LAN camera IPs |
| `secure_cookie` | `SECURE_COOKIE` | `false` locally; set `true` behind HTTPS |
| `segment_seconds` | JSON only | `2`; keyframe-aligned segment length |
| `segment_max_age_seconds` | JSON only | `120`; unpinned rolling segment retention |
| `clip_max_age_hours` | JSON only | `168` (7 days); clips and thumbnails |
| `max_media_bytes` | JSON only | `10737418240` (10 GiB); combined media budget |
| `demo` | `DEMO` | `false`; `true` forces mock detector and permits local files |

### Production Deployment Checklist
- Place behind an **HTTPS reverse proxy** (Nginx/Caddy/Traefik) and set `"secure_cookie": true` when exposing outside localhost.
- Keep `detector/service.py` bound to `127.0.0.1:8765` (intentionally unauthenticated local service).
- Only literal-IP `rtsp://` / `rtsps://` hosts are accepted (hostnames, loopback, link-local, and multicast are rejected to prevent DNS rebinding/SSRF).
- Back up the stopped server's entire `data/` directory (`credential.key`, SQLite DB/WAL, and media together).

---

## API Reference

All request/response bodies are JSON except JPEG snapshots/media and SSE. Mutating requests require a valid session cookie and header `X-IntrusionGuard: 1`.

| Method | Path | Behavior |
|---|---|---|
| `POST` | `/api/login` | `{username,password}` → session cookie |
| `POST` | `/api/logout` | Invalidate current session |
| `GET` | `/api/me` | Current username and role |
| `POST` | `/api/users` | Admin create/update `{username,password,role}` |
| `GET / POST` | `/api/cameras` | List / create camera |
| `GET / PUT / DELETE` | `/api/cameras/{id}` | Read / update / stop and delete camera |
| `POST` | `/api/cameras/{id}/test` | Test saved source, return JPEG or `502` |
| `GET` | `/api/cameras/{id}/snapshot` | Latest full-frame JPEG (`503` until available) |
| `GET / POST` | `/api/cameras/{id}/zones` | List / create zones |
| `PUT / DELETE` | `/api/zones/{id}` | Hot-edit / delete zone |
| `GET` | `/api/events` | Filter events (`camera`, `since`, `until`, `state`, `acked`) |
| `POST` | `/api/events/{id}/ack` | Admin acknowledgement with username and timestamp |
| `DELETE` | `/api/events/{id}` | Admin delete event record and associated clip/thumbnail |
| `GET / HEAD` | `/api/events/{id}/clip` | Range-capable MP4 (`?download=1` adds attachment header) |
| `GET / HEAD` | `/api/events/{id}/thumbnail` | Full-frame candidate thumbnail |
| `GET` | `/api/status` | Camera online, recording, inference fps, errors, alarm, boxes |
| `GET` | `/api/stream/events` | SSE notifications and periodic heartbeat |

---

## Testing

```bash
# Go unit & API tests
CGO_ENABLED=0 go test -buildvcs=false -mod=vendor ./...

# Build binary & run full end-to-end integration test (ffmpeg + SQLite + mock detector)
./scripts/build.sh
python3 tests/e2e.py

# MediaPipe detector smoke test
.venv/bin/python tests/detector_smoke.py
```

---

## Project Structure

```text
├── cmd/intrusionguard/    # Server entrypoint
├── internal/
│   ├── api/               # Authenticated REST, SSE hub, safe media serving
│   ├── camera/            # Per-camera workers, tracking, zone evaluation
│   ├── config/            # JSON + environment configuration loader
│   ├── detector/          # Detector client & mock implementation
│   ├── model/             # Domain models & defaults
│   ├── recorder/          # Rolling MKV segments, spool pinning, MP4 muxing & retention
│   ├── source/            # URL policy validation & ffmpeg JPEG capture
│   ├── store/             # SQLite persistence & AES-GCM credential encryption
│   └── zones/             # Polygon geometry, aspect-ratio filtering & schedules
├── detector/              # Python MediaPipe EfficientDet-Lite0 HTTP service
├── web/                   # Embedded HTML/CSS/JS dashboard
├── scripts/               # Build, run, and demo scripts (bash & PowerShell)
├── tests/                 # End-to-end integration & detector smoke tests
└── vendor/                # Vendored Go dependencies for offline builds
```
