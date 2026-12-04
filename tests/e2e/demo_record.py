"""Record a baton demo in a sandbox (stand-in accounts and agents) and render it as an animated SVG.

usage (Windows, needs `pip install pywinpty pyte`, node):
    python tests/e2e/demo_record.py path\to\baton.exe . docs/demo.svg [--dump]
"""
import html, json, os, pathlib, queue, shutil, sys, tempfile, threading, time
import pyte
from winpty import PtyProcess

EXE, REPO, OUT = os.path.abspath(sys.argv[1]), pathlib.Path(sys.argv[2]), sys.argv[3]
DUMP = '--dump' in sys.argv
COLS, ROWS = 96, 24

# stand-in agents: the e2e fakes, with a friendlier line for the demo
fake = pathlib.Path(tempfile.mkdtemp(prefix='batondemo-fake'))
shutil.copytree(REPO / 'tests' / 'e2e' / 'fake', fake, dirs_exist_ok=True)
js = (fake / 'fake.js').read_text()
js = js.replace("console.log(line);", "console.log(agent === 'claude' ? `\\n  [stand-in claude] account folder ${home ? path.basename(home) : '.claude'}  ${args.includes('--resume') ? 'resumed chat ' + args[args.indexOf('--resume') + 1].slice(0, 8) : 'new chat'}\\n  > build the login page\\n  ... working ... done. /exit\\n` : `\\n  [stand-in ${agent}] reads .baton-handoff.md and carries on\\n`);")
(fake / 'fake.js').write_text(js)

home = pathlib.Path(tempfile.mkdtemp(prefix='batondemo'))
(home / '.baton').mkdir()
(home / '.codex').mkdir(); (home / '.codex' / 'auth.json').write_text('{}')
for d, mail in [('.claude', 'me@personal.example'), ('.claude-work', 'me@work.example')]:
    (home / d).mkdir()
    (home / d / '.credentials.json').write_text('{}')  # stand-in login: only its existence is checked
    j = home / ('.claude.json' if d == '.claude' else d + '/.claude.json')
    j.write_text(json.dumps({'oauthAccount': {'emailAddress': mail}}))
demo_root = pathlib.Path('C:/Users/Public/baton-demo')  # neutral path: the chat menu shows the folder
if demo_root.exists():  # only ever delete a folder this run created
    sys.exit(f'{demo_root} already exists; move it away first')
proj = demo_root / 'shop'; proj.mkdir(parents=True)
json.dump([{'name': 'personal', 'dir': '', 'agent': 'claude'},
           {'name': 'work', 'dir': str(home / '.claude-work'), 'agent': 'claude'},
           {'name': 'codex', 'dir': '', 'agent': 'codex'}], open(home / '.baton' / 'accounts.json', 'w'))
env = {k: v for k, v in os.environ.items() if not k.startswith(('BATON_', 'CLAUDE_', 'CODEX_'))}
env.update(BATON_HOME=str(home / '.baton'), BATON_USER_HOME=str(home), BATON_EXE=EXE, BATON_NO_SPINNER='1',
           PATH=str(fake) + os.pathsep + os.environ['PATH'], FAKE_LOG=str(home / 'fake.log'))

screen = pyte.Screen(COLS, ROWS)
stream = pyte.Stream(screen)
p = PtyProcess.spawn([EXE], cwd=str(proj), env=env, dimensions=(ROWS, COLS))
q = queue.Queue()


def reader():
    try:
        while True:
            q.put(p.read(4096))
    except Exception:
        pass


threading.Thread(target=reader, daemon=True).start()


def grab():
    rows = []
    for y in range(ROWS):
        line = screen.buffer[y]
        rows.append([(line[x].data, line[x].fg, line[x].bold, line[x].reverse, line[x].bg) for x in range(COLS)])
    return rows


frames = []


def capture(t, hold):
    """Record every screen state for t seconds (animations included); the last one is shown for hold."""
    end, last, seen = time.time() + t, None, []
    while time.time() < end:
        try:
            stream.feed(q.get(timeout=0.02))
            continue  # more output may follow: only snapshot once the terminal is quiet
        except queue.Empty:
            pass
        disp = '\n'.join(screen.display)
        if disp != last:
            seen.append((grab(), time.time()))
            last = disp
    for i, (rows, t0) in enumerate(seen):
        frames.append((rows, max(0.03, seen[i + 1][1] - t0) if i + 1 < len(seen) else hold))
    if DUMP:
        print('-' * COLS)
        print('\n'.join(screen.display).rstrip())


capture(3.0, 2.2)                           # start screen (mascot) and account menu
for key, hold in [('\r', 2.2),              # personal -> chat menu
                  ('\r', 2.4),              # new chat -> stand-in claude runs, then "pass the baton?"
                  ('s', 2.4),               # pass the baton -> account menu (work preselected)
                  ('\r', 2.6),              # work: relay handoff animation, then "Continue this chat"
                  ('\r', 2.4),              # same chat continues on work
                  ('s', 1.6),
                  ('\x1b[B', 0.8), ('\x1b[B', 1.2),  # move to codex
                  ('\r', 2.6),              # codex: handoff animation, then the handoff menu
                  ('\r', 3.0)]:             # handoff
    p.write(key)
    capture(2.4, hold)
if p.isalive():
    p.terminate(force=True)
shutil.rmtree(home, ignore_errors=True); shutil.rmtree(fake, ignore_errors=True); shutil.rmtree(demo_root, ignore_errors=True)

# ---- render: one <g> per frame, shown in turn by CSS keyframes
PAL = {'default': '#d0d4dc', 'black': '#3b4048', 'red': '#ef6b73', 'green': '#8fd18a', 'brown': '#e5c07b', 'yellow': '#e5c07b',
       'blue': '#61afef', 'magenta': '#c678dd', 'cyan': '#56c8d8', 'white': '#e6e6e6', 'brightblack': '#7f848e'}
CW, LH, PAD, TOP = 9.0, 19.0, 16, 34
W, H = int(COLS * CW + 2 * PAD), int(ROWS * LH + TOP + PAD)
total = sum(h for _, h in frames)
out = [f'<svg xmlns="http://www.w3.org/2000/svg" width="{W}" height="{H}" viewBox="0 0 {W} {H}" font-family="Consolas, Menlo, monospace" font-size="15">',
       '<style>g.f{opacity:0;animation:show %.1fs infinite steps(1)} text{white-space:pre}' % total]
t = 0.0
for i, (_, hold) in enumerate(frames):
    a, b = t / total * 100, (t + hold) / total * 100
    out.append('@keyframes s%d{0%%{opacity:0}%.3f%%{opacity:1}%.3f%%{opacity:0}}' % (i, a, b) if i else
               '@keyframes s0{0%%{opacity:1}%.3f%%{opacity:0}}' % b)
    out.append('g.f%d{animation-name:s%d}' % (i, i))
    t += hold
out.append('</style>')
out.append(f'<rect width="{W}" height="{H}" rx="10" fill="#1e2127"/>')
for i, c in enumerate(['#ff5f56', '#ffbd2e', '#27c93f']):
    out.append(f'<circle cx="{20 + i * 20}" cy="17" r="6" fill="{c}"/>')
out.append(f'<text x="{W / 2}" y="22" fill="#7f848e" text-anchor="middle" font-size="13">baton demo (stand-in accounts and agents)</text>')
for i, (rows, _) in enumerate(frames):
    out.append(f'<g class="f f{i}">')
    for y, cells in enumerate(rows):
        text = ''.join(c[0] for c in cells).rstrip()
        if not text:
            continue
        spans, x0 = [], 0
        while x0 < len(text):
            fg, bold, rev, bg = cells[x0][1], cells[x0][2], cells[x0][3], cells[x0][4]
            x1 = x0
            while x1 < len(text) and cells[x1][1:] == (fg, bold, rev, bg):
                x1 += 1
            seg = html.escape(text[x0:x1])
            col = PAL.get(fg, '#' + fg if len(fg) == 6 else PAL['default'])
            if bg != 'default' and not rev:
                out.append(f'<rect x="{PAD + x0 * CW}" y="{TOP + y * LH - 14}" width="{(x1 - x0) * CW}" height="{LH}" fill="{PAL.get(bg, "#" + bg if len(bg) == 6 else "#3e4451")}"/>')
                col = '#1e2127'  # dark text on a highlighted row
            if rev:
                out.append(f'<rect x="{PAD + x0 * CW}" y="{TOP + y * LH - 14}" width="{(x1 - x0) * CW}" height="{LH}" fill="{col}"/>')
                col = '#1e2127'
            w = ' font-weight="bold"' if bold else ''
            spans.append(f'<tspan x="{PAD + x0 * CW}" fill="{col}"{w}>{seg}</tspan>')
            x0 = x1
        out.append(f'<text y="{TOP + y * LH}">{"".join(spans)}</text>')
    out.append('</g>')
out.append('</svg>')
pathlib.Path(OUT).write_text('\n'.join(out), encoding='utf-8')
print(f'{len(frames)} frames, {total:.1f}s loop -> {OUT}')
