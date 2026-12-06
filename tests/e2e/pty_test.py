"""End-to-end test of the baton binary in a real pseudo-terminal, with stand-in agents (tests/e2e/fake).

Run on Windows (needs `pip install pywinpty`, node, git):   python tests/e2e/pty_test.py path\\to\\baton.exe
Every scenario starts from a fresh fake home; exit code 1 if any check fails.
"""
import json, os, pathlib, queue, re, shutil, subprocess, sys, tempfile, threading, time
from winpty import PtyProcess

EXE = os.path.abspath(sys.argv[1])
FAKE = pathlib.Path(__file__).parent / 'fake'
failed = []


def check(name, ok):
    print(('  ok   ' if ok else '  FAIL ') + name)
    if not ok:
        failed.append(name)


class Home:
    def __init__(self, accounts):
        self.dir = pathlib.Path(tempfile.mkdtemp(prefix='batone2e'))
        self.baton = self.dir / '.baton'; self.baton.mkdir()
        (self.dir / '.codex').mkdir()
        (self.dir / '.codex' / 'auth.json').write_text('{}')
        self.proj = self.dir / 'proj'; self.proj.mkdir()
        self.log = self.dir / 'fake.log'
        json.dump([dict(a, dir=str(self.dir / a['dir']) if a.get('dir') else '') for a in accounts], open(self.baton / 'accounts.json', 'w'))
        self.env = dict(os.environ, BATON_HOME=str(self.baton), BATON_USER_HOME=str(self.dir), BATON_EXE=EXE,
                        FAKE_LOG=str(self.log), PATH=str(FAKE) + os.pathsep + os.environ['PATH'], BATON_FANOUT_DRY='1')
        self.env.pop('CLAUDE_CONFIG_DIR', None)

    def calls(self):
        return self.log.read_text().splitlines() if self.log.exists() else []

    def run(self, args, keys, wait=2.0, cwd=None):
        p = PtyProcess.spawn([EXE] + args, cwd=str(cwd or self.proj), env=self.env, dimensions=(40, 160))
        q, out = queue.Queue(), []

        def rd():
            try:
                while True: q.put(p.read(4096))
            except Exception: pass
        threading.Thread(target=rd, daemon=True).start()

        def drain(t):
            end = time.time() + t
            while time.time() < end:
                try: out.append(q.get(timeout=0.1))
                except queue.Empty: pass
        drain(wait)
        for k in keys:
            p.write({'ENTER': '\r', 'ESC': '\x1b', 'DOWN': '\x1b[B'}.get(k, k)); drain(1.5)
        drain(1)
        if p.isalive(): p.terminate(force=True)
        return re.sub(r'\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07]*\x07', '', ''.join(out))

    def accounts(self):
        return [(a['name'], a['agent']) for a in json.load(open(self.baton / 'accounts.json', encoding='utf-8-sig'))]

    def close(self):
        shutil.rmtree(self.dir, ignore_errors=True)


TWO = [{'name': 'main', 'agent': 'claude'}, {'name': 'work', 'dir': '.claude-work', 'agent': 'claude'}]

print('switch account, same chat, flags kept, prompt not repeated')
h = Home(TWO)
h.run(['--model', 'opus', 'fix it'], ['ENTER', 'ENTER', 's', '2', 'ENTER', 'ENTER'])
c = h.calls()
check('first run: main, new chat with flags and prompt', len(c) >= 1 and 'home=[.claude]' in c[0] and '--model | opus | fix it | --session-id' in c[0])
sid = c[0].split('--session-id | ')[1].split(' ')[0].rstrip(']') if c else ''
check('second run: work account continues the same chat', len(c) >= 2 and 'home=[.claude-work]' in c[1] and f'--resume | {sid}' in c[1] and 'fix it' not in c[1])
h.close()

print('add a codex account from the menu (uses ~/.codex), start it')
h = Home(TWO)
h.run([], ['m', '1', 'cx\r', '2', 'ENTER', 'ENTER'])
check('codex account added with ~/.codex', ('cx', 'codex') in h.accounts())
check('codex started with CODEX_HOME=.codex', any('FAKE-CODEX home=[.codex]' in l for l in h.calls()))
h.close()

print('claude -> codex handoff, then codex -> claude handoff')
h = Home(TWO + [{'name': 'cx', 'dir': '.codex', 'agent': 'codex'}])
h.run([], ['ENTER', 'ENTER', 's', '3', 'ENTER', 's', '2', 'ENTER', 'ENTER'])
c = h.calls()
notes = list((h.baton / 'handoffs').glob('*.md'))
check('codex got the handoff prompt', any(l.startswith('FAKE-CODEX') and 'Read the handoff notes' in l for l in c))
check('claude (work) got the handoff prompt in a new chat', any('home=[.claude-work]' in l and '--session-id' in l and 'Read the handoff notes' in l for l in c))
text = notes[0].read_text() if notes else ''
check('last note carries the codex chat (title, request, reply)', '## Last codex chat: Signup button' in text and 'add a signup button' in text and 'Added the signup button.' in text)
h.close()

print('delete the codex account: its own folder is kept')
h = Home(TWO + [{'name': 'cx', 'dir': '.codex', 'agent': 'codex'}])
out = h.run([], ['m', '3', '3', 'y\r', '8', 'ESC'])
check('deleted from the list', ('cx', 'codex') not in h.accounts())
check('~/.codex still there', (h.dir / '.codex' / 'auth.json').exists())
check('says it kept the folder', "it is codex's own folder" in out)
h.close()

# Ctrl+C is not tested here: ConPTY's win32-input-mode does not turn a written \x03 into a Ctrl+C event
# (checked with node alone). It is covered by TestCtrlCReachesChild on Linux/macOS CI and a manual check.

print('fan-out: terminal worker without result -> b -> resumed in the background')
h = Home(TWO)
subprocess.run(['git', 'init', '-q'], cwd=h.proj); subprocess.run(['git', '-c', 'user.email=t@t', '-c', 'user.name=t', 'commit', '-q', '--allow-empty', '-m', 'i'], cwd=h.proj)
r = subprocess.run([EXE, 'fan', 'new', 'e2e'], cwd=h.proj, env=h.env, capture_output=True, text=True)
run_id = r.stdout.split()[1]
d = h.baton / 'fanout' / run_id
(d / 'plan.json').write_text('{"tasks":[{"id":1,"title":"Part","owns":["a/**"],"account":"main"}]}')
(d / 'brief.md').write_text('b'); (d / 'card-1.md').write_text('c')
subprocess.run([EXE, 'fan', 'start', run_id, 'tabs'], cwd=h.proj, env=h.env, capture_output=True)
out = h.run(['fan', 'run', run_id, '1', '-i'], ['b'], wait=3.0, cwd=d / 'wt' / '1')
check('asked to keep it running', 'has no result yet' in out)
time.sleep(4)
st = json.load(open(d / 'task-1.json'))
check('resumed in the background with the same chat', st['status'] in ('working', 'no result', 'done') and sum('Continue: follow' in l for l in h.calls()) == 1)
h.close()

print('start codex on a claude chat (continue a chat from another tool)')
h = Home(TWO + [{'name': 'cx', 'agent': 'codex'}])
h.run([], ['ENTER', 'ENTER', 'ENTER'])         # main: new claude chat, then quit
h.run([], ['3', '4', '1'])                     # cx, "Continue a chat from another tool...", the claude chat
c = h.calls()
check('codex started on a handoff note from the claude chat', len(c) == 2 and 'FAKE-CODEX' in c[1] and 'handoff notes' in c[1])
h.close()

print('\n' + ('ALL PASSED' if not failed else f'{len(failed)} FAILED: ' + '; '.join(failed)))
sys.exit(1 if failed else 0)
