#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
./scripts/build.sh

if [[ $# -eq 0 && -f config.json ]]; then
  set -- -config config.json
fi

if [[ "${DETECTOR_TYPE:-mediapipe}" == mock ]]; then
  exec ./bin/intrusionguard "$@"
fi

if [[ ! -x .venv/bin/python ]]; then echo 'Create .venv and install detector/requirements.txt first (see RUN.md).'; exit 1; fi

.venv/bin/python detector/service.py &
detector_pid=$!
server_pid=''
cleanup() { [[ -z "$server_pid" ]] || kill "$server_pid" 2>/dev/null || true; kill "$detector_pid" 2>/dev/null || true; wait 2>/dev/null || true; }
trap cleanup EXIT INT TERM

# Wait for detector to be healthy
for i in {1..30}; do
  if kill -0 "$detector_pid" 2>/dev/null; then
    if curl -s http://127.0.0.1:8765/health >/dev/null 2>&1; then
      break
    fi
  else
    echo 'Detector exited; check its error above.'
    exit 1
  fi
  sleep 0.2
done

./bin/intrusionguard "$@" &
server_pid=$!
wait "$server_pid"
