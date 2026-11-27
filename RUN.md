# Run IntrusionGuard in Google Antigravity's terminal

Open the extracted **intrusionguard** folder in the IDE. These are ordinary terminal commands; no Antigravity extension or cloud account is needed. Use separate terminal tabs where indicated.

**Verification labels:** Linux build, Python install, detector smoke test, ffmpeg demo generation and the application integration flow were run here. Windows and macOS commands are provided but **not runtime-verified in this sandbox**. Windows amd64 compilation was checked separately. Package-manager installation commands were not run. See TEST_RESULTS.md.

## 1. Prerequisites and version checks

Required: Go **1.22+**, Python **3.9–3.12** (prefer 3.12; not 3.13+ for this pinned detector), ffmpeg and ffprobe on PATH. The demo additionally needs ffmpeg's `libx264` encoder. Python is not needed for mock demo operation, but is used by the optional integration test.

Linux/macOS bash:

```bash
go version
python3 --version
ffmpeg -version
ffprobe -version
```

Windows PowerShell — not runtime-verified here:

```powershell
go version
py -3.12 --version
ffmpeg -version
ffprobe -version
```

If missing:

- **Go:** use the OS-specific installer/archive from <https://go.dev/doc/install>. Windows: run its MSI and reopen the terminal. macOS: run its PKG and reopen. Linux: install the archive for your architecture as described there, and add its `bin` directory to PATH. Verify the resulting version is at least 1.22.
- **Python:** install Python 3.12 from your OS package manager or a suitable 3.12 release at <https://www.python.org/downloads/>. On Windows include the launcher/PATH option; on macOS use the matching installer. On Ubuntu 24.04 the following installs Python 3.12, venv support and ffmpeg (installation command not run here):

  ```bash
  sudo apt update
  sudo apt install -y python3 python3-venv ffmpeg unzip
  ```

- **ffmpeg:** official download guidance links OS packages/binaries at <https://ffmpeg.org/download.html>. On Windows extract a linked build, then add the directory containing `ffmpeg.exe` and `ffprobe.exe` to user PATH via “Edit environment variables for your account”. Reopen the IDE terminal. On macOS use a linked binary build or your existing package manager, placing both executables on PATH. Installation itself is not sandbox-verified.

Use a normal writable local directory and allow at least 1 GB free for extracted source/build dependencies, plus your planned video storage. No GCC/CGO is needed for the Go server. A new target OS/architecture needs its appropriate Go toolchain and Python wheels.

## 2. Unzip, enter project, install detector requirements

Run from the folder containing the downloaded ZIP.

Linux/macOS bash (macOS not runtime-verified):

```bash
unzip intrusionguard.zip
cd intrusionguard
chmod +x scripts/*.sh
python3 -m venv .venv
.venv/bin/python -m pip install --upgrade pip
.venv/bin/python -m pip install -r detector/requirements.txt
./scripts/build.sh
```

If `python3 --version` is outside 3.9–3.12, use `python3.12 -m venv .venv` instead. The tested interpreter was Python 3.12.14 on Linux x86_64. Installing pip requirements requires internet or a pre-provisioned wheel cache. This ZIP includes the model and vendored Go source, not cross-platform Python wheels.

Windows PowerShell — not runtime-verified:

```powershell
Expand-Archive -Path .\intrusionguard.zip -DestinationPath .
Set-Location .\intrusionguard
py -3.12 -m venv .venv
.\.venv\Scripts\python.exe -m pip install --upgrade pip
.\.venv\Scripts\python.exe -m pip install -r .\detector\requirements.txt
.\scripts\build.ps1
```

If PowerShell blocks the locally downloaded scripts, inspect them first, then unblock the project scripts:

```powershell
Get-ChildItem .\scripts\*.ps1 | Unblock-File
```

Do not disable machine-wide execution policy. If organizational policy still blocks scripts, use the direct `go build` and Python/server commands below.

## 3. Start real detector and server

Production mode has **no built-in default password**. The first server run requires a 12–72 byte password. The bootstrap password creates the initial admin only; changing this environment variable later does not reset an existing account.

### Two terminals: Linux/macOS bash

Terminal 1, from the project root:

```bash
.venv/bin/python detector/service.py
```

Terminal 2, from the project root:

```bash
read -rsp 'Choose initial admin password (12+ characters): ' ADMIN_PASSWORD
printf '\n'
export ADMIN_PASSWORD
./scripts/build.sh
./bin/intrusionguard -config config.example.json
```

Open **http://127.0.0.1:8080**, sign in as **admin** with your chosen password. Stop with Ctrl+C. The Python detector also needs Ctrl+C when run separately.

### Two terminals: Windows PowerShell — not runtime-verified

Terminal 1:

```powershell
.\.venv\Scripts\python.exe .\detector\service.py
```

Terminal 2:

```powershell
$credential = Get-Credential -UserName admin -Message 'Choose initial IntrusionGuard admin password (12+ characters)'
$env:ADMIN_PASSWORD = $credential.GetNetworkCredential().Password
$env:CGO_ENABLED = '0'
go build -buildvcs=false -mod=vendor -trimpath -o bin/intrusionguard.exe ./cmd/intrusionguard
.\bin\intrusionguard.exe -config .\config.example.json
```

The password is passed to the server through the process environment; keep this machine/account trusted. Stop with Ctrl+C.

### One-command alternative (starts server and detector)

Set `ADMIN_PASSWORD` as above, then:

Linux/macOS:

```bash
./scripts/run.sh -config config.example.json
```

Windows PowerShell — not runtime-verified:

```powershell
.\scripts\run.ps1 -Config .\config.example.json
```

The wrapper uses the default local detector port 8765. For a custom detector host/port, use two terminals and align `DETECTOR_URL` with `service.py --host ... --port ...`. Do not run the wrapper while a separately started detector already occupies the port.

To run the server against an already-running detector, use the two-terminal server command. For mock mode without a Python child, set `DETECTOR_TYPE=mock` before `run.sh`/`run.ps1`.

## 4. Hardware-free demo

Stop any server using port 8080 first. Python/MediaPipe is unnecessary for this demo. The scripts generate a full-frame test-pattern video and loop it as a permitted local file source. Mock detections simulate a person crossing the center polygon; the test pattern itself is not a recognized person.

Linux/macOS (Linux flow verified; macOS not runtime-verified):

```bash
unset ADMIN_PASSWORD
unset DATA_DIR
./scripts/demo.sh
```

Windows PowerShell — not runtime-verified:

```powershell
Remove-Item Env:ADMIN_PASSWORD -ErrorAction SilentlyContinue
Remove-Item Env:DATA_DIR -ErrorAction SilentlyContinue
.\scripts\demo.ps1
```

Open **http://127.0.0.1:8080**. Fresh-demo credentials:

- Username: **admin**
- Password: **Demo-Change-Me-123!**

This fixed password is only for demo mode. Data goes into `data-demo/`, separate from `data/`. An existing demo DB retains its original password. If you need a fresh demo without deleting evidence, choose a new `DATA_DIR`, such as `data-demo-2`.

Expected on a normally responsive machine:

1. A “Demo field · synthetic detector” tile appears; its snapshot shows a test pattern. Capture and recording become online within several seconds.
2. A candidate appears around 7 seconds after mock inference starts; a confirmed event and red INTRUSION banner appear around **9–15 seconds**.
3. After the synthetic person leaves, the clip becomes available around **25–35 seconds**. Actual CPU load and segment timing can delay this. Mock movement repeats every 24 seconds.
4. Event history → Play or Download. Clips remain full-frame **960×540 H.264**, copied from the generated source. Acknowledge clears the banner for that event; any other unacknowledged confirmation keeps it red.
5. Camera → zone editor shows the preset fence polygon. Moving the zone changes subsequent decisions without restarting capture.

In Windows, environment values set by the demo script persist in that terminal. Before running real cameras there:

```powershell
Remove-Item Env:DEMO -ErrorAction SilentlyContinue
Remove-Item Env:DATA_DIR -ErrorAction SilentlyContinue
```

## 5. Add a real camera and draw the first zone

1. Run non-demo mode. Sign in as admin. Go to **Cameras & zones → Add camera**.
2. Enter a name and camera URL such as `rtsp://username:password@192.168.18.50:554/stream1`. Replace this example with your actual camera path; percent-encode reserved characters in credentials. Only literal IP hosts are supported.
3. Leave 5 fps, 640 decode width, 5-second pre/post-roll and TCP initially. Save. The URL disappears from the UI by design; a blank URL on later edits keeps the saved value.
4. Select the saved camera and click **Test saved stream**. A successful test displays its snapshot below. If it fails, check the camera path, credentials, network and transport.
5. In the zone editor, select **New zone**. Click at least three points around the intrusion area. Click **Undo point** if needed. Keep the camera's aspect ratio; coordinates are normalized automatically.
6. Give the zone a name; choose **Intrusion**, reference **Foot**, dwell **2**, frames **10**. Save. Either threshold can confirm; set frames to 0 for dwell-only or dwell to 0 for consecutive-frames-only.
7. To adjust a saved polygon, select it and drag vertices, or drag inside it to move the whole shape. Save again.
8. Add an **Ignore** polygon around a location that should never cause an alarm, such as a public path. Ignore precedence applies independently of intrusion-zone filters.
9. Test with representative footage/person movement before relying on alerts. Front/back/side facing makes no explicit difference; only person-model evidence and the configured rules apply.

For LAN dashboard access, change `listen` to `0.0.0.0:8080`, use the server's actual LAN IP in browsers, and restrict access with a firewall. Use HTTPS through your reverse proxy and `secure_cookie: true` outside a trusted local setup. RTSP cameras commonly limit simultaneous client sessions; this design uses two per camera, plus one temporary connection for “Test stream”.

## 6. Tests and tuning

From the project root, Linux/macOS:

```bash
CGO_ENABLED=0 go test -buildvcs=false -mod=vendor ./...
./scripts/build.sh
python3 tests/e2e.py
.venv/bin/python tests/detector_smoke.py
```

The end-to-end script uses a temporary DB and a free local port, generates `demo.mp4` if needed, starts/stops its own server, and tests actual ffmpeg clips. The detector smoke test starts its own detector on a free port and checks model loading plus blank-image inference. It does not need a camera.

Windows PowerShell — not runtime-verified:

```powershell
$env:CGO_ENABLED = '0'
go test -buildvcs=false -mod=vendor ./...
.\scripts\build.ps1
py -3.12 .\tests\e2e.py
.\.venv\Scripts\python.exe .\tests\detector_smoke.py
```

The integration script's signal/shutdown assertions have only been exercised on Linux. Use the included tests as a starting point for Windows acceptance testing. Optional Linux race test needs a working C compiler because Go's race instrumentation uses CGO:

```bash
CGO_ENABLED=1 go test -buildvcs=false -race -mod=vendor ./...
```

Tune from the dashboard:

- **Detect fps:** start at 5; use observed inference fps to judge whether the CPU can keep up. More cameras share the Python detector's serialized CPU inference.
- **Confirmation:** increase dwell/frames to reduce transient alarms; reducing them raises sensitivity and false-positive risk.
- **Confidence/min area:** reduce carefully for distant people; larger false detections may then need exclusion zones. The service score floor must be at or below your desired zone threshold.
- **Pre/post-roll:** camera settings; increase segment retention in config before increasing pre-roll beyond its allowed buffer.
- **Retention:** copy `config.example.json` to `config.json`, edit `clip_max_age_hours`, `segment_max_age_seconds`, `max_media_bytes`, then run `-config config.json` after restart. Existing media may be removed according to the new limits.

Creating a viewer is an admin API operation. Example on bash, with password prompts (not stored in command history); Python is used to safely produce JSON:

```bash
read -rsp 'Admin password: ' IG_ADMIN_PASS; printf '\n'; export IG_ADMIN_PASS
python3 -c 'import json,os; print(json.dumps({"username":"admin","password":os.environ["IG_ADMIN_PASS"]}))' | curl -sS -c session.cookies -H 'X-IntrusionGuard: 1' -H 'Content-Type: application/json' --data-binary @- http://127.0.0.1:8080/api/login
unset IG_ADMIN_PASS
read -rsp 'New viewer password (12+ characters): ' IG_VIEWER_PASS; printf '\n'; export IG_VIEWER_PASS
python3 -c 'import json,os; print(json.dumps({"username":"viewer","password":os.environ["IG_VIEWER_PASS"],"role":"viewer"}))' | curl -sS -b session.cookies -H 'X-IntrusionGuard: 1' -H 'Content-Type: application/json' --data-binary @- http://127.0.0.1:8080/api/users
unset IG_VIEWER_PASS
rm session.cookies
```

The API operations are tested; these interactive prompt commands were not executed here. Keep the temporary cookie file private. An existing user's password/role can be updated with the same endpoint.

## 7. Troubleshooting

| Symptom | Check / action |
|---|---|
| `ffmpeg` not found | Run `ffmpeg -version`; add the binary directory to PATH and reopen the terminal. Set `FFMPEG` to an absolute executable path for the server. Demo scripts also require ffmpeg on PATH. |
| Go reports “Unknown option: version” | `go` may be another program. Run `command -v go` (bash) or `Get-Command go` (PowerShell); fix PATH to the actual Go toolchain. |
| RTSP will not connect | Verify literal camera IP, route, camera stream path, credentials and connection limits. Try TCP first; change the camera's Transport to UDP when appropriate. Loopback/link-local addresses are intentionally rejected. |
| Detector unreachable | Start `service.py` in its venv, inspect terminal output and match `detector_url`. Optional check: `curl http://127.0.0.1:8765/health`. Recording continues independently. |
| GPU/EGL warning from MediaPipe | The CPU delegate can still load successfully. Confirm the health endpoint; this build intentionally targets CPU. |
| No module/wheel for MediaPipe | Check Python 3.9–3.12 and architecture compatibility. Use a supported interpreter/platform; the verified combination is Linux x86_64 Python 3.12. |
| Port already in use | Stop the old process or set `LISTEN=127.0.0.1:8081` (bash: `export LISTEN=...`; PowerShell: `$env:LISTEN='127.0.0.1:8081'`). Open that port in the browser. |
| Login fails after changing env password | Bootstrap does not overwrite existing accounts. Use another admin to update the user. For a throwaway demo choose a fresh data directory. Never delete a real data directory to reset a password. |
| Clip is pending | Wait until presence ends plus dropout, post-roll and segment closure. Check recorder status, source keyframe interval, overlapping candidate events and `clip_error`. |
| MP4 downloads but will not play | Check source codec. H.264 is the easiest browser target; H.265 support varies. Recording intentionally does not transcode. |
| Zone has wrong shape after drawing | Select the saved zone, drag vertices, save. Self-crossing or zero-area polygons are rejected. Snapshot and canvas use the source's full aspect ratio. |
| Low actual inference fps | Reduce camera count/cadence or use a faster detector. Increasing fps cannot force a slow CPU to process faster. Recording has a separate ffmpeg path. |
| Windows path/permission errors | Extract to a writable local folder, avoid protected Program Files, quote paths with spaces, and ensure antivirus/firewall policies permit local server/media processes. Prefer an absolute `data_dir` when launching outside the project root. |
| Disk pressure warning | Inspect free space, retention settings and `spool/` recovery files. Stop the affected camera before manually cleaning evidence. Active/pinned media can exceed the soft budget. |
| Offline Go build | Dependencies are vendored. Use `-mod=vendor`; do not run `go mod tidy` or remove `vendor/` on an offline host. |

### Backup / rollback

Stop the Go server, then copy the whole configured data directory to a backup location. Keep `credential.key`, SQLite DB/WAL files and media together. To roll back application code, restore a previous extracted project and its compatible backed-up data directory. V1 remains separate and untouched. Do not run two versions against the same DB at once.
