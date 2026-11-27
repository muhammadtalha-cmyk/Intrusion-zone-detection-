"""Run with the detector venv's Python from the project root."""
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.request
import urllib.error
from pathlib import Path
import socket
s=socket.socket();s.bind(('127.0.0.1',0));port=s.getsockname()[1];s.close()
p=subprocess.Popen([sys.executable,'detector/service.py','--port',str(port)])
try:
    url=f'http://127.0.0.1:{port}'
    for _ in range(120):
        try:
            with urllib.request.urlopen(url+'/health',timeout=1) as r:
                assert json.load(r)['person_only'];break
        except OSError:time.sleep(.25)
    else:raise AssertionError('detector did not start')
    import cv2
    import numpy as np
    ok, jpg=cv2.imencode('.jpg',np.zeros((360,640,3),np.uint8));assert ok
    req=urllib.request.Request(url+'/detect',data=jpg.tobytes(),headers={'Content-Type':'image/jpeg'})
    with urllib.request.urlopen(req,timeout=15) as r:
        boxes=json.load(r);assert isinstance(boxes,list)
        assert boxes==[],f'Unexpected blank-image detections: {boxes}'
    try:
        urllib.request.urlopen(urllib.request.Request(url+'/detect',data=b'invalid'),timeout=5)
        raise AssertionError('bad JPEG accepted')
    except urllib.error.HTTPError as e:assert e.code==400
    print('PASS bundled model loads, CPU inference on blank full frame, normalized JSON contract, invalid-JPEG rejection')
finally:
    p.terminate();p.wait(timeout=10)
