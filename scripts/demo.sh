#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
command -v ffmpeg >/dev/null || { echo 'Install ffmpeg first.'; exit 1; }
if [[ ! -f demo.mp4 ]]; then
 ffmpeg -hide_banner -loglevel error -y -f lavfi -i 'testsrc2=size=960x540:rate=15' -t 24 -c:v libx264 -threads 1 -pix_fmt yuv420p -g 30 -keyint_min 30 -sc_threshold 0 demo.mp4
fi
./scripts/build.sh
export DEMO=true
export DATA_DIR="${DATA_DIR:-data-demo}"
export LISTEN="${LISTEN:-127.0.0.1:8080}"
echo 'Demo: http://127.0.0.1:8080 | admin / Demo-Change-Me-123! (unless overridden)'
echo 'Synthetic boxes on test-pattern video; not a detection-accuracy test.'
exec ./bin/intrusionguard "$@"
