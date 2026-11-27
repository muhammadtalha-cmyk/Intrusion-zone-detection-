# Verification record

Date: 2026-11-12. Tests ran in the build sandbox, not on a real perimeter installation.

## Environment actually used

- Linux x86_64
- Go 1.23.12
- Python 3.12.14
- ffmpeg/ffprobe 7.1.5
- MediaPipe 0.10.21, NumPy 1.26.4, OpenCV contrib 4.11.0.86
- CPU inference via TensorFlow Lite XNNPACK; no GPU required

## Passed

| Check | Evidence / scope |
|---|---|
| 13 Go tests | All passed; `tests/unit-results.txt` includes names and output |
| Offline vendored test run | `GOPROXY=off GOSUMDB=off CGO_ENABLED=0 go test -buildvcs=false -count=1 -mod=vendor -v ./...` |
| Go race checks | `go test -race -mod=vendor ./...`; output in `tests/race-results.txt` |
| Go vet | Completed without diagnostics |
| JavaScript syntax | `node --check web/app.js` |
| Python syntax | `python3 -m py_compile detector/service.py tests/e2e.py tests/detector_smoke.py` |
| Go builds | Linux amd64 CGO-disabled build, Windows amd64 cross-compile, macOS arm64 cross-compile |
| Detector requirements | Installed successfully into a clean Linux Python 3.12 venv |
| Real bundled model | Loaded and ran CPU inference on a blank 640×360 full-frame JPEG; returned an empty normalized-box array; invalid JPEG rejected. See `tests/detector-results.txt` |
| One-command real-mode launcher | `scripts/run.sh` built and started Go plus MediaPipe; login worked; termination completed |
| Source model integrity | Bundled asset SHA-256 matches the file cloned from V1; see `detector/MODEL.md` |

### End-to-end application test

`python3 tests/e2e.py` passed with **real ffmpeg capture, recording, SQLite, HTTP APIs and mock detections**. It exercised:

- Anonymous API rejection and admin login.
- Runtime camera auto-start and both capture/recording becoming healthy.
- Snapshot JPEG delivery.
- Candidate-to-confirmed progression, saved event and active alarm state.
- Actual clip finalization after the episode, including rolling segment selection and stream-copy MP4 mux.
- ffprobe verification: H.264, original **960×540** frame resolution and nontrivial clip duration.
- Clip HTTP Range request: **206**, requested 100-byte response and Content-Range header.
- Full-frame thumbnail and acknowledgement attribution.
- Zone updates while the camera remained online.
- SSE initial resynchronization message.
- A second simultaneous camera starting successfully, then being deleted at runtime.
- Camera disable/re-enable and stream-test JPEG.
- Viewer read access, configuration-write rejection and acknowledgement rejection.
- Clean server termination, with captured ffmpeg child PIDs absent afterward on Linux.

Actual output is in `tests/e2e-results.txt`. The script creates a temporary DB and uses a free local port. It does not make RTSP/network-camera connections.

### Unit-test scope

Geometry: point inclusion and boundaries, empty polygons, rectangle/polygon edge overlap and containment, ignore precedence, disabled ignore, normalized-coordinate and type validation.

State: candidate, frames confirmation, dropout grace, consecutive-hit reset, observed dwell, episode end, cooldown suppression and re-entry.

Schedule: weekday selection, local timezone, overnight window carrying into the next day, exclusive end boundary, always-on behavior.

Safety/API: forbidden URL schemes/addresses/hostnames, private-network flag, local-file dev flag, JPEG splitting, path traversal, authentication/roles, CSRF Origin check, encrypted credential persistence, URL masking and blank-update retention.

Tracking/detector: identity through movement/dropout, expiry, HTTP request/response contract and malformed normalized boxes.

Retention: age expiry, oldest-first budget eviction, preserving pinned evidence and reporting budget pressure.

## Not verified / explicitly limited

- **No real RTSP camera or outdoor footage.** No claim about detection accuracy, small/distant-person recall, false-positive rate, camera latency or actual fence protection.
- RTSP reconnect after network loss, UDP transport, RTSPS certificates and camera-specific stream limits were not exercised.
- **Browser visual/interaction testing was blocked.** A Playwright/Chromium launch failed because the sandbox disallowed a required socket (`Operation not permitted`). No successful browser screenshots or playback test is claimed. JavaScript syntax and server-side media range behavior passed; canvas interaction and HTML5 playback still need browser acceptance testing.
- Windows/macOS **runtime and launcher execution were not tested**. Cross-compilation is not runtime verification. PowerShell cleanup and media behavior need a Windows host test.
- Go 1.22, Python 3.9–3.11, ARM runtime, other ffmpeg versions and offline Python-wheel installation were not exercised.
- No prolonged soak test, multi-camera throughput benchmark, real disk-full injection, abrupt power-loss recovery or model-accuracy evaluation.
- Tripwire is a documented extension point, not an implemented option.
- Media size is a soft limit when active/pinned footage alone exceeds it. Failed spool recovery and abrupt-stop orphan segments may require manual maintenance.
- In-browser playback remains dependent on source codec/browser support; recording deliberately does not transcode.
- Latest-10,000 event display limit and no automatic long-event splitting; see README.

These boundaries are part of the delivered baseline, not hidden production-readiness claims.
