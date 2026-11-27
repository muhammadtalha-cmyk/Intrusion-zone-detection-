#!/usr/bin/env python3
"""Integration test: run from project root after scripts/build.sh. Uses only stdlib."""
import http.cookiejar
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import tempfile
import time
import urllib.request
import urllib.error

root = Path(__file__).resolve().parents[1]
os.chdir(root)
exe = root / 'bin' / ('intrusionguard.exe' if os.name == 'nt' else 'intrusionguard')
assert exe.exists(), 'Build first'
if not Path('demo.mp4').exists():
    subprocess.run(['ffmpeg', '-hide_banner', '-loglevel', 'error', '-y', '-f', 'lavfi', '-i',
                    'testsrc2=size=960x540:rate=15', '-t', '24', '-c:v', 'libx264', '-threads', '1',
                    '-pix_fmt', 'yuv420p', '-g', '30', '-keyint_min', '30', '-sc_threshold', '0', 'demo.mp4'], check=True)
sock = socket.socket(); sock.bind(('127.0.0.1', 0)); port = sock.getsockname()[1]; sock.close()
base = f'http://127.0.0.1:{port}'
jar = http.cookiejar.CookieJar()
client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))

def request(path, method='GET', data=None, headers=None):
    body = json.dumps(data).encode() if data is not None else None
    req = urllib.request.Request(base + path, data=body, method=method,
                                 headers={'Content-Type': 'application/json', 'X-IntrusionGuard': '1', **(headers or {})})
    try:
        with client.open(req, timeout=15) as resp:
            raw = resp.read()
            value = json.loads(raw) if 'application/json' in resp.headers.get('Content-Type', '') else raw
            return resp.status, value, resp.headers
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read(), exc.headers

def wait_for(fn, seconds=45):
    end = time.time() + seconds
    while time.time() < end:
        value = fn()
        if value:
            return value
        time.sleep(.5)
    raise AssertionError('Timed out waiting for condition')

with tempfile.TemporaryDirectory(prefix='ig-e2e-') as data_dir:
    env = dict(os.environ, DEMO='true', DATA_DIR=data_dir, LISTEN=f'127.0.0.1:{port}',
               ADMIN_USER='admin', ADMIN_PASSWORD='test-password-123')
    log = open(Path(data_dir)/'server.log', 'w+')
    proc = subprocess.Popen([str(exe)], env=env, stdout=log, stderr=log)
    try:
        for _ in range(120):
            try:
                if request('/api/status')[0] == 401:
                    break
            except OSError:
                pass
            if proc.poll() is not None:
                raise AssertionError('server exited')
            time.sleep(.1)
        assert request('/api/login', 'POST', {'username':'admin','password':'test-password-123'})[0] == 200
        print('PASS login and anonymous API rejection', flush=True)
        code, cams, _ = request('/api/cameras'); assert code == 200 and len(cams) == 1 and cams[0]['rtsp_url'] == ''
        cid = cams[0]['id']
        status = wait_for(lambda: next((s for s in request('/api/status')[1] if s['online'] and s['recording']), None))
        assert request(f'/api/cameras/{cid}/snapshot')[0] == 200
        print('PASS capture and independent recording online', flush=True)
        confirmed = wait_for(lambda: next((e for e in request('/api/events')[1] if e['state']=='confirmed'), None))
        assert any(s['active_intrusion'] for s in request('/api/status')[1])
        print('PASS persisted confirmed event and active alarm', flush=True)
        event = wait_for(lambda: next((e for e in request('/api/events')[1] if e['id']==confirmed['id'] and e['clip_path']), None), 45)
        eid = event['id']
        code, clip, _ = request(f'/api/events/{eid}/clip'); assert code == 200 and len(clip)>1000
        code, piece, headers = request(f'/api/events/{eid}/clip', headers={'Range':'bytes=0-99'})
        assert code==206 and len(piece)==100 and headers.get('Content-Range')
        tempclip = Path(data_dir)/'verify.mp4'; tempclip.write_bytes(clip)
        meta = json.loads(subprocess.check_output(['ffprobe','-v','error','-show_streams','-show_format','-of','json',str(tempclip)]))
        assert meta['streams'][0]['width']==960 and meta['streams'][0]['height']==540
        assert meta['streams'][0]['codec_name']=='h264' and float(meta['format']['duration'])>5
        assert request(f'/api/events/{eid}/thumbnail')[0]==200
        assert request(f'/api/events/{eid}/ack','POST',{})[0]==200
        assert request(f'/api/events?acked=true')[1][0]['acknowledged_by']=='admin'
        print('PASS original-resolution H.264 clip, HTTP range, thumbnail and acknowledgement', flush=True)
        z = request(f'/api/cameras/{cid}/zones')[1][0]; z['name']='Edited live'; z['enabled']=False
        assert request('/api/zones/'+str(z['id']),'PUT',z)[0]==200
        assert request(f'/api/cameras/{cid}/zones')[1][0]['name']=='Edited live'
        assert request('/api/status')[1][0]['online']
        print('PASS zone edit without stopping camera', flush=True)
        with client.open(base+'/api/stream/events', timeout=5) as stream:
            assert b'resync' in stream.readline()
        code, second, _ = request('/api/cameras','POST',{'name':'Second camera','rtsp_url':str(root/'demo.mp4'),'enabled':True})
        assert code == 201
        wait_for(lambda: len([x for x in request('/api/status')[1] if x['online'] and x['recording']])==2)
        assert request(f"/api/cameras/{second['id']}",'DELETE')[0]==204
        assert len(request('/api/status')[1])==1
        print('PASS SSE resync and concurrent second-camera add/delete', flush=True)
        cam=cams[0]; cam['enabled']=False
        assert request(f'/api/cameras/{cid}','PUT',cam)[0]==200
        assert not request('/api/status')[1][0]['online']
        cam['enabled']=True
        assert request(f'/api/cameras/{cid}','PUT',cam)[0]==200
        wait_for(lambda:request('/api/status')[1][0]['online'])
        assert request(f'/api/cameras/{cid}/test','POST',{})[0]==200
        print('PASS runtime disable/re-enable and stream test', flush=True)
        assert request('/api/users','POST',{'username':'viewer','password':'viewer-password-123','role':'viewer'})[0]==201
        request('/api/logout','POST',{})
        assert request('/api/login','POST',{'username':'viewer','password':'viewer-password-123'})[0]==200
        assert request('/api/cameras','POST',{})[0]==403
        assert request(f'/api/events/{eid}/ack','POST',{})[0]==403
        assert request('/api/events')[0]==200
        print('PASS viewer read-only enforcement', flush=True)
    finally:
        children = set()
        taskdir = Path(f'/proc/{proc.pid}/task')
        if taskdir.exists():
            for f in taskdir.glob('*/children'):
                try: children.update(int(p) for p in f.read_text().split())
                except FileNotFoundError: pass
        proc.send_signal(signal.SIGTERM if os.name!='nt' else signal.SIGINT)
        try:
            proc.wait(timeout=15)
        except subprocess.TimeoutExpired:
            proc.kill(); proc.wait(); raise AssertionError('graceful shutdown timed out')
        log.seek(0); print(log.read(), end=''); log.close()
        for pid in children:
            assert not Path(f'/proc/{pid}').exists(), f'child process leaked: {pid}'
    assert proc.returncode==0, proc.returncode
    print('PASS graceful shutdown', flush=True)
