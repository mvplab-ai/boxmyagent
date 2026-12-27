"""Run the Mac client against a disposable, offline Linux namespace controller."""
from pathlib import Path
import argparse
import http.client
import json
import os
import select
import shlex
import shutil
import socket
import subprocess
import tempfile
import time

ROOT = Path(__file__).resolve().parent.parent
REMOTE = """
import os, pathlib, shutil, socket, subprocess, sys, tempfile
os.umask(0o077)
with tempfile.TemporaryDirectory(prefix='boxmyagent-', dir='/var/tmp') as private:
    binary = shutil.copy(sys.argv[1], private+'/boxmyagentd')
    os.chdir(private)
    options = ['--data','data','--master-key','master']
    token = subprocess.check_output([binary,'init',*options], text=True).strip()
    if len(sys.argv)>3:
        import json
        cfg={'openai':{'models':[sys.argv[4]],'endpoint':'http://127.0.0.1:'+sys.argv[3]+'/v1/chat/completions'}}
        pathlib.Path('models.json').write_text(json.dumps(cfg))
        options+=['--models','models.json']
    proc = subprocess.Popen([binary,'serve',*options,'--dev','--backend','local',
       '--listen','127.0.0.1:'+sys.argv[2]], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL)
    try:
        print(token,flush=True)
        sys.stdin.read(1)
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=15)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()
            raise
"""

def run(*args, **kw):
    return subprocess.run(args, check=True, **kw)

def output(*args):
    return subprocess.check_output(args, text=True, stdin=subprocess.DEVNULL, timeout=20).strip()

def wait_ready(proc, port, token):
    """Check this private controller directly, without proxies or redirects."""
    if not token.startswith('abx_'):
        raise RuntimeError('disposable controller bootstrap failed')
    deadline=time.monotonic()+12
    while time.monotonic()<deadline and proc.poll() is None:
        conn=http.client.HTTPConnection('127.0.0.1', port, timeout=5)
        try:
            conn.request('GET', '/v1/health', headers={'Authorization':'Bearer '+token})
            response=conn.getresponse()
            if response.status!=200:
                raise RuntimeError('disposable controller did not accept its new key')
            health=json.load(response)
            if not isinstance(health, dict) or health.get('project')!='default' or health.get('ok') is not True or not any(
                    isinstance(b, dict) and b.get('name')=='local' and b.get('available') and b.get('egress') is False
                    for b in health.get('backends', [])):
                raise RuntimeError('Linux namespace probe failed')
            return f'http://127.0.0.1:{port}'
        except (ConnectionError, TimeoutError):
            time.sleep(.1)
        finally:
            conn.close()
    raise RuntimeError('disposable controller did not start')

def demo(env, ssh, binary):
    run('sh', 'examples/smoke.sh', env=env)
    run('python3', '-B', 'sdk/smoke.py', env=env)
    run(*ssh, shlex.join(['python3','-B',str(ROOT/'tests/recovery.py'),str(binary)]))
    client = str(ROOT/'bin/boxmyagent')
    box = json.loads(run(client,'--json','create','--disk-mb','100', env=env,
                         capture_output=True, text=True).stdout)['id']
    reply = run(client,'terminal',box,input=b'echo terminal-$((6*7))\nexit\n',
                capture_output=True,env=env,timeout=15)
    if b'terminal-42' not in reply.stdout:
        raise RuntimeError('missing terminal output')
    print('PASS native CLI to WebSocket to Linux PTY',flush=True)

def main(tmp, on_ready=None):
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--demo',action='store_true')
    parser.add_argument('--managed',action='store_true')
    parser.add_argument('--managed-shell',action='store_true')
    args=parser.parse_args([] if on_ready else None)
    if not on_ready:
        os.chdir(ROOT)
    vm=json.loads(output("podman","machine","inspect","--format","{{json .SSHConfig}}"))
    identity=vm['IdentityPath']
    port=vm['Port']
    pub=output('podman','machine','ssh','cat /etc/ssh/ssh_host_ed25519_key.pub').split()
    if pub[0]!='ssh-ed25519':
        raise RuntimeError('missing Podman VM host key')
    hosts=tmp/'hosts'
    hosts.write_text(f'[127.0.0.1]:{port} {pub[0]} {pub[1]}\n')
    ssh=['ssh','-o',f'UserKnownHostsFile={hosts}','-o','StrictHostKeyChecking=yes',
         '-o','IdentitiesOnly=yes','-o','BatchMode=yes','-o','ExitOnForwardFailure=yes',
         '-p',str(port),'-i',identity,vm['RemoteUsername']+'@127.0.0.1']
    binary=ROOT/'bin/linux/boxmyagentd'
    with socket.socket() as sock:
        sock.bind(('127.0.0.1',0))
        local=sock.getsockname()[1]
    remote=int(output(*ssh, "python3 -c 'import socket;s=socket.socket();s.bind((\"127.0.0.1\",0));print(s.getsockname()[1])'"))
    options=[]
    forwards=[]
    if args.managed or args.managed_shell:
        port=int(os.environ["BOXMYAGENT_FIXTURE_PORT"])
        model_port=int(output(*ssh,"python3 -c 'import socket;s=socket.socket();s.bind((\"127.0.0.1\",0));print(s.getsockname()[1])'"))
        forwards=['-R',f'127.0.0.1:{model_port}:127.0.0.1:{port}']
        options=[str(model_port),os.environ["BOXMYAGENT_FIXTURE_MODEL"]]
    service=[*ssh[:-1],*forwards,'-L',f'127.0.0.1:{local}:127.0.0.1:{remote}',ssh[-1],
             shlex.join(['python3','-c',REMOTE,str(binary),str(remote),*options])]
    with subprocess.Popen(service,stdin=subprocess.PIPE,stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL if on_ready else None,
                          text=True,start_new_session=True) as proc:
        try:
            if not select.select([proc.stdout], [], [], 25)[0]:
                raise RuntimeError('disposable controller bootstrap timed out')
            token=proc.stdout.readline().strip()
            url=wait_ready(proc,local,token)
            if on_ready:
                return on_ready(url,token)
            env=dict(os.environ,PATH=str(ROOT/'bin')+os.pathsep+os.environ['PATH'],
                     BOXMYAGENT_URL=url,BOXMYAGENT_API_KEY=token,HOME=str(tmp))
            if args.managed:
                run('python3','-B','tests/managed.py',env=env)
            elif args.demo:
                demo(env,ssh,binary)
            else:
                print('Disposable offline Linux service. Exit the shell to remove its data.',flush=True)
                print('Try boxmyagent run --collect reports -- python3 -B run_tests.py',flush=True)
                fixture=shutil.copytree(ROOT/'examples/first-run',tmp/'first-run')
                run('/bin/sh','-i',env=env,cwd=fixture)
        finally:
            proc.stdin.close()
            try:
                status=proc.wait(timeout=20)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
                raise
            if on_ready and status:
                raise RuntimeError('Podman machine did not confirm controller shutdown')

if __name__=='__main__':
    with tempfile.TemporaryDirectory(prefix='boxmyagent-client-') as directory:
        main(Path(directory))
