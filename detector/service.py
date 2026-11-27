#!/usr/bin/env python3
"""V1 MediaPipe HTTP service adapted to person-only, full-frame normalized boxes."""
import argparse
import json
import threading
from pathlib import Path
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import cv2
import numpy as np
import mediapipe as mp
from mediapipe.tasks import python as mp_python
from mediapipe.tasks.python import vision


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--model', default=str(Path(__file__).with_name('efficientdet_lite0.tflite')))
    parser.add_argument('--host', default='127.0.0.1')
    parser.add_argument('--port', type=int, default=8765)
    parser.add_argument('--score', type=float, default=0.15)
    parser.add_argument('--max-results', type=int, default=50)
    args = parser.parse_args()
    detector = vision.ObjectDetector.create_from_options(vision.ObjectDetectorOptions(
        base_options=mp_python.BaseOptions(model_asset_path=args.model),
        score_threshold=args.score, max_results=args.max_results,
        category_allowlist=['person']))
    lock = threading.Lock()

    class Handler(BaseHTTPRequestHandler):
        def setup(self):
            super().setup()
            self.connection.settimeout(10)

        def send_json(self, status, obj):
            body = json.dumps(obj).encode()
            self.send_response(status)
            self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_GET(self):
            if self.path == '/health':
                self.send_json(200, {'ok': True, 'model': 'efficientdet-lite0', 'person_only': True})
            else:
                self.send_json(404, {'error': 'not found'})

        def do_POST(self):
            if self.path != '/detect':
                return self.send_json(404, {'error': 'not found'})
            try:
                size = int(self.headers.get('Content-Length', '0'))
            except ValueError:
                return self.send_json(400, {'error': 'invalid length'})
            if not 0 < size <= 8 * 1024 * 1024:
                return self.send_json(413, {'error': 'JPEG must be 1 byte to 8 MiB'})
            data = self.rfile.read(size)
            bgr = cv2.imdecode(np.frombuffer(data, np.uint8), cv2.IMREAD_COLOR)
            if bgr is None:
                return self.send_json(400, {'error': 'invalid image'})
            h, w = bgr.shape[:2]
            if w * h > 12_000_000:
                return self.send_json(413, {'error': 'image dimensions too large'})
            rgb = np.ascontiguousarray(cv2.cvtColor(bgr, cv2.COLOR_BGR2RGB))
            image = mp.Image(image_format=mp.ImageFormat.SRGB, data=rgb)
            if not lock.acquire(timeout=1):
                return self.send_json(503, {'error': 'detector busy'})
            try:
                result = detector.detect(image)
                boxes = []
                for det in result.detections:
                    b = det.bounding_box
                    x1, y1 = max(0, b.origin_x), max(0, b.origin_y)
                    x2, y2 = min(w, b.origin_x+b.width), min(h, b.origin_y+b.height)
                    if x2 > x1 and y2 > y1:
                        boxes.append(dict(x=x1/w, y=y1/h, w=(x2-x1)/w,
                                          h=(y2-y1)/h, score=float(det.categories[0].score)))
            except Exception:
                return self.send_json(500, {'error': 'inference failed'})
            finally:
                lock.release()
            self.send_json(200, boxes)

        def log_message(self, *_):
            pass

    print(f'Person detector: http://{args.host}:{args.port}', flush=True)
    server = ThreadingHTTPServer((args.host, args.port), Handler)
    server.daemon_threads = True
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()
        detector.close()

if __name__ == '__main__':
    main()
