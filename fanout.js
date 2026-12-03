#!/usr/bin/env node
'use strict';
// baton fan-out: split one task across accounts and coding agents, each worker in its own git worktree.
// The lead (Claude, via the /fanout command) plans; this script runs, shows and merges the work.
//
//   new <goal>               create a run for the repo in the current folder; prints its folder
//   accounts                 accounts, agents and usage room (for the lead's assignment)
//   plan [run]               check plan.json / brief.md / card-<id>.md and print the plan table
//   start [run] [bg|tabs]    create worktrees and start workers: bg = headless auto-edit, tabs = visible terminals
//   watch [run]              live dashboard (also: baton fan)
//   status [run]             one-shot compact status (for the lead)
//   wait [run] [minutes]     block until every worker stopped (default 60), then print status
//   open <run> <id>          move a worker to a visible terminal, same chat
//   stop <run> <id>          stop a worker
//   collect [run]            commit leftovers, merge finished branches into fan/<run>, print results
//   cleanup [run]            remove the run's worktrees and the merged task branches
//   list                     runs
//   run <run> <id> [-i] [--resume]   (internal) worker wrapper
// [run] defaults to the newest run.

const fs = require('fs');
const os = require('os');
const path = require('path');
const crypto = require('crypto');
const { spawn, spawnSync } = require('child_process');
const { AGENTS, lastChat, onPath } = require('./agents.js');

const HOME = os.homedir();
const ROOT = path.join(HOME, '.baton');
const RUNS = path.join(ROOT, 'fanout');
const WIN = process.platform === 'win32';
const PROMPT = 'Read .fanout/WORKER.md and follow it.';
const RESUME_PROMPT = 'Continue: follow .fanout/WORKER.md until your task is done.';
const ACTIVE = ['starting', 'working', 'in terminal'];
const C = { dim: '\x1b[2m', b: '\x1b[1m', r: '\x1b[0m', g: '\x1b[32m', y: '\x1b[33m', red: '\x1b[31m', c: '\x1b[36m', m: '\x1b[35m' };

// ---------- small helpers ----------
const die = msg => { console.error(msg); process.exit(1); };
const readJson = (f, d) => { try { return JSON.parse(fs.readFileSync(f, 'utf8').replace(/^﻿/, '')); } catch (_) { return d; } };
const writeJson = (f, o) => { const t = `${f}.${process.pid}.tmp`; fs.writeFileSync(t, JSON.stringify(o, null, 2)); fs.renameSync(t, f); };
const exists = f => { try { fs.accessSync(f); return true; } catch (_) { return false; } };
const short = (s, n) => { s = String(s || '').replace(/\s+/g, ' ').trim(); return s.length > n ? s.slice(0, n - 1) + '…' : s; };
const pad = (s, n) => { s = String(s); const len = [...s.replace(/\x1b\[[0-9;]*m/g, '')].length; return len >= n ? s : s + ' '.repeat(n - len); };
const tokens = f => { try { return Math.round(fs.readFileSync(f, 'utf8').length / 4); } catch (_) { return 0; } };
function git(cwd, args) {
  const r = spawnSync('git', args, { cwd, encoding: 'utf8' });
  return { ok: r.status === 0, out: (r.stdout || '').trimEnd(), err: (r.stderr || '').trim() };   // keep leading spaces: porcelain needs them
}
const flat = a => (Array.isArray(a) ? a : a ? [a] : []).flatMap(x => (Array.isArray(x) ? x : [x]));
const accounts = () => flat(readJson(path.join(ROOT, 'accounts.json'), [])).filter(a => a && a.name);
const agentOf = a => (a && a.agent) || 'claude';
const ago = ms => { const m = Math.floor(ms / 60000); return m < 60 ? `${m}m` : `${Math.floor(m / 60)}h ${m % 60}m`; };

function runDir(run) {
  if (run) { const d = path.join(RUNS, run); if (!exists(path.join(d, 'run.json'))) die(`No fan-out run '${run}'.`); return d; }
  let runs = [];
  try { runs = fs.readdirSync(RUNS).filter(r => exists(path.join(RUNS, r, 'run.json'))); } catch (_) { /* none yet */ }
  if (!runs.length) die('No fan-out runs yet. Start one with /fanout <task> inside Claude.');
  return path.join(RUNS, runs.sort().pop());                 // ids start with the date, so the last is the newest
}
const loadRun = dir => ({ dir, id: path.basename(dir), ...readJson(path.join(dir, 'run.json'), {}), plan: readJson(path.join(dir, 'plan.json'), { tasks: [] }) });
const taskFile = (run, id) => path.join(run.dir, `task-${id}.json`);
const taskState = (run, id) => readJson(taskFile(run, id), { status: 'planned' });
const setTask = (run, id, patch) => { const s = { ...taskState(run, id), ...patch }; writeJson(taskFile(run, id), s); return s; };
const wtOf = (run, id) => path.join(run.dir, 'wt', String(id));
const branchOf = (run, id) => `fan/${run.id}/w${id}`;
const mergeBranch = run => `fan/${run.id}/all`;
const accOf = task => accounts().find(a => a.name === task.account);

// ---------- usage room (Claude accounts; snapshots saved by statusline.js) ----------
function usage(acc) {
  if (agentOf(acc) !== 'claude') return null;
  const s = readJson(path.join(ROOT, 'usage', acc.name.replace(/[^\w-]/g, '_') + '.json'), null);
  if (!s) return null;
  const now = Date.now();
  const pct = w => (!w ? null : w.resets_at && w.resets_at * 1000 <= now ? 0 : Math.round(w.used_percentage));
  return { five: pct(s.five_hour), seven: pct(s.seven_day), resets: s.five_hour && s.five_hour.resets_at, age: now - (s.updatedAt || now) };
}

// ---------- how to start a worker ----------
const sh = a => (/[\s"&|<>^()%!,;]/.test(a) ? `"${a.replace(/"/g, '""')}"` : a);
function workerCommand(run, task, { interactive, resume, sid }) {
  const acc = accOf(task) || die(`Account '${task.account}' no longer exists.`);
  const agent = agentOf(acc);
  const env = { ...process.env, BATON_FANOUT: `${run.id}/${task.id}` };
  delete env.CLAUDECODE;                                      // workers are fresh sessions, not nested in the lead
  const model = task.model || acc.model || '';
  let cmd, args;
  if (agent === 'claude') {
    if (acc.dir) env.CLAUDE_CONFIG_DIR = acc.dir; else delete env.CLAUDE_CONFIG_DIR;
    cmd = 'claude';
    const auto = ['--output-format', 'stream-json', '--verbose', '--permission-mode', 'acceptEdits', '--allowedTools', 'Bash'];
    args = interactive ? (resume ? ['--resume', sid] : [PROMPT, '--session-id', sid])
      : resume ? ['-p', RESUME_PROMPT, '--resume', sid, ...auto] : ['-p', PROMPT, '--session-id', sid, ...auto];
    if (model) args.push('--model', model);
  } else {
    const ag = AGENTS[agent] || die(`Unknown agent '${agent}'.`);
    delete env.CLAUDE_CONFIG_DIR;
    env[ag.homeEnv] = acc.dir || path.join(HOME, ag.home);
    cmd = ag.cmd;
    const m = model ? ag.model(model) : [];
    if (agent === 'codex') {
      args = interactive ? (resume && sid ? ['resume', sid, ...m] : [...m, resume ? RESUME_PROMPT : PROMPT])
        : resume && sid ? ['exec', 'resume', '--json', '-c', 'sandbox_mode=workspace-write', ...m, sid, RESUME_PROMPT]
          : ['exec', '--json', '-s', 'workspace-write', ...m, resume ? RESUME_PROMPT : PROMPT];
    } else {                                                  // copilot
      const r = resume && sid ? [`--resume=${sid}`] : [];
      args = interactive ? [...r, ...m, ...(resume && sid ? [] : ['-i', resume ? RESUME_PROMPT : PROMPT])]
        : [...r, ...m, '-p', resume ? RESUME_PROMPT : PROMPT, '--allow-all-tools', '--no-ask-user', '--output-format', 'json'];
    }
  }
  return { agent, acc, cmd, args, env };
}

function spawnAgent(c, opts) {
  // npm installs the agents as .cmd shims on Windows, which need a shell; every argument is quoted.
  return WIN ? spawn([c.cmd, ...c.args].map(sh).join(' '), { ...opts, env: c.env, shell: true })
    : spawn(c.cmd, c.args, { ...opts, env: c.env });
}

function spawnDetached(args) {
  const p = spawn(process.execPath, [__filename, ...args], { detached: true, stdio: 'ignore', windowsHide: true });
  p.unref();
  return p.pid;
}

function killTree(pid) {
  if (!pid) return;
  try {
    if (WIN) spawnSync('taskkill', ['/PID', String(pid), '/T', '/F'], { stdio: 'ignore' });
    else process.kill(-pid, 'SIGTERM');                       // detached wrapper = its own process group
  } catch (_) { try { process.kill(pid); } catch (__) { /* already gone */ } }
}
const alive = pid => { if (!pid) return false; try { process.kill(pid, 0); return true; } catch (e) { return e.code === 'EPERM'; } };

// ---------- worker wrapper (runs detached for bg, or inside a terminal pane) ----------
function findSid(run, task, c) {
  if (c.agent === 'claude') return taskState(run, task.id).sessionId;
  const chat = lastChat(c.agent, c.env[AGENTS[c.agent].homeEnv], wtOf(run, task.id));
  return chat && chat.id;
}

async function cmdRun(runId, id, flags) {
  const run = loadRun(runDir(runId));
  const task = run.plan.tasks.find(t => String(t.id) === String(id)) || die(`No task ${id}.`);
  const interactive = flags.includes('-i'), resume = flags.includes('--resume');
  let st = taskState(run, id);
  const acc = accOf(task);
  let sid = st.sessionId;
  if (agentOf(acc) === 'claude' && !sid) sid = crypto.randomUUID();
  const c = workerCommand(run, task, { interactive, resume: resume && !!(sid || agentOf(acc) !== 'claude'), sid });
  const wt = wtOf(run, id);
  st = setTask(run, id, { status: interactive ? 'in terminal' : 'working', pid: process.pid, mode: interactive ? 'tabs' : 'bg',
    sessionId: sid || '', startedAt: st.startedAt || Date.now(), endedAt: null, exit: null });
  const result = path.join(wt, '.fanout', 'result.md');

  if (!interactive) {
    fs.mkdirSync(path.join(run.dir, 'logs'), { recursive: true });
    const fd = fs.openSync(path.join(run.dir, 'logs', `${id}.log`), 'a');
    const child = spawnAgent(c, { cwd: wt, stdio: ['ignore', fd, fd], windowsHide: true });
    child.on('error', e => { setTask(run, id, { status: 'failed', note: `could not start ${c.cmd}: ${e.message}`, endedAt: Date.now() }); process.exit(1); });
    setTask(run, id, { childPid: child.pid });
    child.on('exit', code => {
      const now = taskState(run, id);
      if (now.pid !== process.pid || now.status !== 'working') return process.exit(0);   // stopped or moved to a terminal
      setTask(run, id, { status: exists(result) ? 'done' : code === 0 ? 'no result' : 'failed', exit: code, endedAt: Date.now(),
        sessionId: findSid(run, task, c) || sid || '' });
      process.exit(0);
    });
    return;
  }

  const line = '─'.repeat(Math.min(process.stdout.columns || 80, 100));
  console.log(`${C.c}${line}\n ${C.b}Worker ${id} · ${task.title}${C.r}${C.c} · ${c.agent}/${c.acc.name}   ${C.dim}${wt}${C.r}`);
  console.log(`${C.c}${C.dim} Same chat as in the background. Exit the agent when you are done (or to send it back to the background).${C.r}\n${C.c}${line}${C.r}`);
  const child = spawnAgent(c, { cwd: wt, stdio: 'inherit' });
  child.on('error', e => {
    setTask(run, id, { status: 'failed', note: `could not start ${c.cmd}: ${e.message}`, endedAt: Date.now() });
    console.log(`${C.red}Could not start ${c.cmd}: ${e.message}${C.r}`);
    setTimeout(() => process.exit(1), 3000);
  });
  child.on('exit', async code => {
    const found = findSid(run, task, c) || sid || '';
    if (exists(result)) {
      setTask(run, id, { status: 'done', exit: code, endedAt: Date.now(), sessionId: found });
      console.log(`\n${C.g}✔ Worker ${id} wrote its result. You can close this pane.${C.r}`);
      return setTimeout(() => process.exit(0), 1500);
    }
    setTask(run, id, { sessionId: found });
    process.stdout.write(`\n${C.y}Worker ${id} has no result yet.${C.r}  [b] keep it running in the background   [Enter] leave it stopped `);
    const key = await readKey();
    if (key === 'b' || key === 'B') {
      setTask(run, id, { status: 'starting' });
      spawnDetached(['run', run.id, String(id), '--resume']);
      console.log(`\n${C.g}Moved to the background. Watch it with: baton fan${C.r}`);
    } else {
      setTask(run, id, { status: 'stopped', exit: code, endedAt: Date.now() });
      console.log(`\nStopped. Restart it later from the dashboard (baton fan, key t).`);
    }
    setTimeout(() => process.exit(0), 1200);
  });
}

function readKey() {
  return new Promise(res => {
    if (!process.stdin.isTTY) return res('');
    process.stdin.setRawMode(true); process.stdin.resume();
    process.stdin.once('data', d => { process.stdin.setRawMode(false); process.stdin.pause(); res(d.toString()); });
  });
}

// ---------- terminals ----------
function openTerminals(run, ids, { dashboard, resume }) {
  const node = process.execPath;
  const title = id => { const t = run.plan.tasks.find(x => String(x.id) === String(id)); return `${id} · ${short(t.title, 22)}`; };
  const workerCmd = id => [node, __filename, 'run', run.id, String(id), '-i', ...(resume ? ['--resume'] : [])];
  if (WIN && onPath('wt')) {
    const a = ['-w', '0'];
    if (dashboard) {
      a.push('new-tab', '--title', `fan ${run.id}`, '--tabColor', '#2aa198', node, __filename, 'watch', run.id);
      ids.forEach((id, i) => {
        const left = ids.length - i;                         // panes still to place, incl. this one
        if (i === 0) a.push(';', 'split-pane', '-H', '--size', '0.78', '--title', title(id), '-d', wtOf(run, id), ...workerCmd(id));
        else a.push(';', 'split-pane', '-V', '--size', (left / (left + 1)).toFixed(2), '--title', title(id), '-d', wtOf(run, id), ...workerCmd(id));
      });
    } else {
      ids.forEach((id, i) => a.push(...(i ? [';'] : []), 'new-tab', '--title', title(id), '-d', wtOf(run, id), ...workerCmd(id)));
    }
    if (process.env.BATON_FANOUT_DRY) return `DRY wt ${a.map(sh).join(' ')}`;   // tests: show, don't open
    spawn('wt', a, { detached: true, stdio: 'ignore' }).unref();
    return 'Opened in Windows Terminal (a new tab in your current window).';
  }
  if (!WIN && onPath('tmux')) {
    const s = `fan-${run.id}`.replace(/[.:]/g, '-');
    const q = arr => arr.map(x => `'${String(x).replace(/'/g, `'\\''`)}'`).join(' ');
    const has = spawnSync('tmux', ['has-session', '-t', s]).status === 0;
    if (!has) spawnSync('tmux', ['new-session', '-d', '-s', s, '-n', 'fan', q(dashboard ? [node, __filename, 'watch', run.id] : workerCmd(ids[0]))]);
    for (const id of dashboard || has ? ids : ids.slice(1)) spawnSync('tmux', ['split-window', '-t', s, '-c', wtOf(run, id), q(workerCmd(id))]);
    spawnSync('tmux', ['select-layout', '-t', s, 'tiled']);
    return process.env.TMUX ? `Opened in tmux session ${s} (switch: tmux switch -t ${s}).` : `Opened in tmux session ${s}. Attach with: tmux attach -t ${s}`;
  }
  const cmds = ids.map(id => `  cd ${sh(wtOf(run, id))} && ${workerCmd(id).map(sh).join(' ')}`).join('\n');
  return `No Windows Terminal / tmux found. Run each worker in its own terminal:\n${cmds}`;
}

// ---------- worktrees ----------
function workerNote(run, task) {
  return [`# You are worker ${task.id} of a fan-out`, '',
    `Several agents work on one goal in parallel, each in its own git worktree. This folder is yours (branch \`${branchOf(run, task.id)}\`).`, '',
    '1. Read `.fanout/brief.md` (shared by all workers) and `.fanout/card.md` (your task).',
    '2. Change only the files your card says you own. If you must touch anything else, keep it minimal and say so in your result.',
    '3. Do not ask questions: make reasonable choices and record them in your result. Do not push, merge or open pull requests.',
    '4. When done, run the check from your card, then commit your work on this branch (if committing fails, leave the changes; the lead commits them).',
    '5. Last step: write `.fanout/result.md`, at most 300 words: what you changed (files), decisions and assumptions,',
    '   check result, and anything the lead must know to merge (interfaces you created or changed, open issues).', ''].join('\n');
}

function addWorktree(run, task) {
  const wt = wtOf(run, task.id);
  if (!exists(wt)) {
    fs.mkdirSync(path.dirname(wt), { recursive: true });
    const r = git(run.repo, ['worktree', 'add', '-q', '-b', branchOf(run, task.id), wt, run.base]);
    if (!r.ok) die(`git worktree add failed for task ${task.id}: ${r.err}`);
  }
  const d = path.join(wt, '.fanout');
  fs.mkdirSync(d, { recursive: true });
  fs.copyFileSync(path.join(run.dir, 'brief.md'), path.join(d, 'brief.md'));
  fs.copyFileSync(path.join(run.dir, `card-${task.id}.md`), path.join(d, 'card.md'));
  fs.writeFileSync(path.join(d, 'WORKER.md'), workerNote(run, task));
  return wt;
}

function excludeFanoutDir(repo) {
  const common = git(repo, ['rev-parse', '--git-common-dir']).out;
  if (!common) return;
  const f = path.join(path.resolve(repo, common), 'info', 'exclude');
  fs.mkdirSync(path.dirname(f), { recursive: true });
  const t = exists(f) ? fs.readFileSync(f, 'utf8') : '';
  if (!/^\/\.fanout\/$/m.test(t)) fs.appendFileSync(f, `${t && !t.endsWith('\n') ? '\n' : ''}/.fanout/\n`);
}

// ---------- plan ----------
function checkPlan(run) {
  const errs = [], warns = [];
  const tasks = run.plan.tasks || [];
  if (!exists(path.join(run.dir, 'brief.md'))) errs.push('brief.md is missing.');
  if (!tasks.length) errs.push('plan.json has no tasks.');
  if (tasks.length > 8) errs.push('At most 8 workers.');
  const ids = new Set(), names = new Set(accounts().map(a => a.name));
  for (const t of tasks) {
    if (!/^[a-z0-9-]+$/i.test(String(t.id))) errs.push(`Task id '${t.id}': use letters, digits or -.`);
    if (ids.has(String(t.id))) errs.push(`Task id ${t.id} is used twice.`);
    ids.add(String(t.id));
    if (!t.title) errs.push(`Task ${t.id} has no title.`);
    if (!names.has(t.account)) errs.push(`Task ${t.id}: account '${t.account}' does not exist.`);
    if (!exists(path.join(run.dir, `card-${t.id}.md`))) errs.push(`card-${t.id}.md is missing.`);
    if (!Array.isArray(t.owns) || !t.owns.length) warns.push(`Task ${t.id} owns no files.`);
  }
  const base = p => String(p).replace(/\\/g, '/').split(/[*?[{]/)[0].replace(/\/+$/, '');
  for (let i = 0; i < tasks.length; i++) for (let j = i + 1; j < tasks.length; j++)
    for (const a of tasks[i].owns || []) for (const b of tasks[j].owns || []) {
      const x = base(a), y = base(b);
      if (x === y || (x && y && (x.startsWith(y + '/') || y.startsWith(x + '/'))) || !x || !y)
        warns.push(`Tasks ${tasks[i].id} and ${tasks[j].id} may touch the same files (${a} / ${b}).`);
    }
  return { errs, warns: [...new Set(warns)] };
}

function printPlan(run) {
  const { errs, warns } = checkPlan(run);
  const accs = accounts();
  console.log(`\n ${C.b}FAN-OUT PLAN${C.r}  ${short(run.goal, 60)}   ${C.dim}run ${run.id}${C.r}`);
  console.log(` ${'─'.repeat(96)}`);
  console.log(` ${C.dim}${pad('#', 4)}${pad('Task', 22)}${pad('Owns', 26)}${pad('Agent · account', 24)}Why${C.r}`);
  for (const t of run.plan.tasks || []) {
    const acc = accs.find(a => a.name === t.account);
    const u = acc && usage(acc);
    const who = `${acc ? agentOf(acc) : '?'}${t.model ? ' ' + t.model : ''} · ${t.account}`;
    console.log(` ${pad(t.id, 4)}${pad(short(t.title, 20), 22)}${pad(short((t.owns || []).join(' '), 24), 26)}${pad(short(who, 22), 24)}${short(t.why || '', 30)}${u && u.five != null ? C.dim + ` (5h ${u.five}%)` + C.r : ''}`);
  }
  console.log(` ${'─'.repeat(96)}`);
  const cards = (run.plan.tasks || []).map(t => tokens(path.join(run.dir, `card-${t.id}.md`)));
  console.log(` ${C.dim}Shared brief ~${tokens(path.join(run.dir, 'brief.md'))} tokens · cards ~${cards.length ? Math.round(cards.reduce((a, b) => a + b, 0) / cards.length) : 0} tokens each · base ${String(run.base).slice(0, 8)}${C.r}`);
  for (const w of warns) console.log(` ${C.y}! ${w}${C.r}`);
  for (const e of errs) console.log(` ${C.red}✖ ${e}${C.r}`);
  return errs.length === 0;
}

// ---------- status ----------
function lastActions(run, id, n) {
  let text = '';
  try {
    const f = path.join(run.dir, 'logs', `${id}.log`);
    const size = fs.statSync(f).size, fd = fs.openSync(f, 'r'), len = Math.min(size, 64 * 1024), buf = Buffer.alloc(len);
    fs.readSync(fd, buf, 0, len, size - len); fs.closeSync(fd); text = buf.toString('utf8');
  } catch (_) { return []; }
  const out = [];
  const pick = o => {                                         // best effort across the three agents' JSON formats
    if (o.type === 'assistant' && o.message && Array.isArray(o.message.content)) {
      for (const p of o.message.content) {
        if (p.type === 'tool_use') { const i = p.input || {}; out.push(`${p.name} ${short(i.file_path || i.command || i.pattern || i.path || i.description || '', 70)}`); }
        else if (p.type === 'text' && p.text.trim()) out.push(short(p.text, 90));
      }
      return;
    }
    if (o.type === 'result') return out.push(`finished (${o.subtype || 'done'})`);
    const seen = new Set();
    const walk = (v, depth) => {
      if (!v || typeof v !== 'object' || depth > 4 || seen.has(v)) return null;
      seen.add(v);
      for (const k of ['command', 'file_path', 'path', 'text', 'message', 'content']) if (typeof v[k] === 'string' && v[k].trim()) return `${k === 'command' ? 'run ' : k.includes('path') ? 'edit ' : ''}${v[k]}`;
      for (const x of Object.values(v)) { const r = walk(x, depth + 1); if (r) return r; }
      return null;
    };
    const r = walk(o, 0); if (r) out.push(short(r, 90));
  };
  for (const l of text.split('\n')) { if (!l.trim()) continue; try { pick(JSON.parse(l)); } catch (_) { out.push(short(l, 90)); } }
  return out.slice(-n);
}

function filesChanged(run, id) {
  const wt = wtOf(run, id);
  if (!exists(wt)) return 0;
  const set = new Set(git(wt, ['diff', '--name-only', run.base]).out.split('\n').filter(Boolean));
  for (const l of git(wt, ['status', '--porcelain']).out.split('\n')) if (l.trim()) set.add(l.slice(3));
  return set.size;
}

function liveState(run, id) {
  const s = taskState(run, id);
  if (ACTIVE.includes(s.status) && s.pid && !alive(s.pid) && Date.now() - (s.startedAt || 0) > 5000) return { ...s, status: 'failed', note: 'worker process ended unexpectedly' };
  return s;
}

function statusLines(run, color) {
  const sym = { done: [C.g, '✔'], working: [C.c, '●'], 'in terminal': [C.m, '▣'], starting: [C.c, '…'], failed: [C.red, '✖'], stopped: [C.y, '■'], 'no result': [C.y, '?'], planned: [C.dim, '·'] };
  return (run.plan.tasks || []).map(t => {
    const s = liveState(run, t.id);
    const [col, ch] = sym[s.status] || [C.dim, '·'];
    const acc = accOf(t);
    return { t, s, label: color ? `${col}${ch} ${s.status}${C.r}` : `${ch} ${s.status}`, who: `${agentOf(acc)}·${t.account}` };
  });
}

function cmdStatus(run) {
  const rows = statusLines(run, false);
  console.log(`run ${run.id} · ${short(run.goal, 70)}`);
  for (const r of rows) console.log(`#${r.t.id} ${pad(r.label, 14)} ${pad(short(r.t.title, 24), 25)} ${pad(r.who, 22)} files:${filesChanged(run, r.t.id)}${r.s.note ? ' (' + r.s.note + ')' : ''}${r.s.status === 'failed' ? '  last log: ' + (lastActions(run, r.t.id, 1)[0] || '-') : ''}`);
  const active = rows.filter(r => ACTIVE.includes(r.s.status)).length;
  console.log(active ? `${active} still running.` : 'All workers stopped. Next: node ~/.baton/fanout.js collect ' + run.id);
}

// ---------- dashboard ----------
function cmdWatch(run) {
  if (!process.stdout.isTTY || !process.stdin.isTTY) return cmdStatus(run);
  let sel = 0, details = false, msg = '', armedKill = null;
  const started = Math.min(...(run.plan.tasks || []).map(t => taskState(run, t.id).startedAt || Date.now()));
  const filesCache = {}; let filesAt = 0;
  const draw = () => {
    const rows = statusLines(run, true);
    if (Date.now() - filesAt > 3000) { for (const r of rows) filesCache[r.t.id] = filesChanged(run, r.t.id); filesAt = Date.now(); }
    const w = Math.max(process.stdout.columns || 100, 80);
    const out = ['\x1b[H\x1b[2J', ` ${C.b}baton fan${C.r} · ${short(run.goal, w - 40)}   ${C.dim}${ago(Date.now() - started)} elapsed${C.r}`, ''];
    out.push(` ${C.dim}${pad('', 2)}${pad('#', 4)}${pad('Task', 20)}${pad('Agent·account', 20)}${pad('State', 15)}${pad('Files', 7)}Last action${C.r}`);
    rows.forEach((r, i) => {
      const last = r.s.status === 'in terminal' ? 'in its terminal pane' : r.s.note || lastActions(run, r.t.id, 1)[0] || '';
      const line = `${pad(i === sel ? `${C.c}›${C.r}` : ' ', 2)}${pad(r.t.id, 4)}${pad(short(r.t.title, 18), 20)}${pad(short(r.who, 18), 20)}${pad(r.label, 15)}${pad(filesCache[r.t.id] || 0, 7)}${short(last, Math.max(w - 82, 20))}`;
      out.push(i === sel ? ` \x1b[7m${line.replace(/\x1b\[0m/g, '\x1b[0m\x1b[7m')}\x1b[0m` : ` ${line}`);
    });
    out.push(` ${C.dim}${'─'.repeat(w - 2)}${C.r}`);
    if (details && rows[sel]) {
      const r = rows[sel];
      out.push(` ${C.b}#${r.t.id} ${r.t.title}${C.r}  ${C.dim}${wtOf(run, r.t.id)}${C.r}`);
      const acts = lastActions(run, r.t.id, 10);
      out.push(...(acts.length ? acts.map(a => `   ${short(a, w - 6)}`) : ['   (no background log yet)']));
      out.push(` ${C.dim}${'─'.repeat(w - 2)}${C.r}`);
    }
    out.push(` ${C.dim}[↑↓] select  [Enter] details  [t] open in terminal  [k] stop  [m] merge finished  [q] quit${C.r}`);
    if (msg) out.push(` ${msg}`);
    process.stdout.write(out.join('\n') + '\n');
  };
  const quit = code => { clearInterval(timer); process.stdout.write('\x1b[?25h'); process.stdin.setRawMode(false); process.exit(code || 0); };
  process.stdout.write('\x1b[?25l');
  process.stdin.setRawMode(true); process.stdin.resume();
  process.stdin.on('data', d => {
    const k = d.toString(), tasks = run.plan.tasks || [], t = tasks[sel];
    msg = ''; if (k !== 'k') armedKill = null;
    if (k === 'q' || k === '\x1b' || k === '\x03') return quit();
    if (k === '\x1b[A' || k === 'K') sel = Math.max(0, sel - 1);
    else if (k === '\x1b[B' || k === 'j' || k === 'J') sel = Math.min(tasks.length - 1, sel + 1);
    else if (k === '\r') details = !details;
    else if (k === 't' && t) msg = moveToTerminal(run, t.id);
    else if (k === 'k' && t) {
      if (armedKill === t.id) { stopWorker(run, t.id); msg = `Stopped worker ${t.id}.`; armedKill = null; }
      else { armedKill = t.id; msg = `${C.y}Press k again to stop worker ${t.id}.${C.r}`; }
    } else if (k === 'm') { clearInterval(timer); process.stdout.write('\x1b[?25h\x1b[H\x1b[2J'); process.stdin.setRawMode(false); cmdCollect(run); process.exit(0); }
    draw();
  });
  const timer = setInterval(draw, 1500);
  draw();
}

function stopWorker(run, id) {
  const s = taskState(run, id);
  setTask(run, id, { status: 'stopped', endedAt: Date.now() });
  killTree(s.pid); killTree(s.childPid);
}

function moveToTerminal(run, id) {
  const s = liveState(run, id);
  if (s.status === 'in terminal') return 'Already open in a terminal.';
  if (!exists(wtOf(run, id))) return 'This worker has not started yet.';
  // pid: null until the terminal's wrapper writes its own, so the killed background pid isn't read as a crash
  if (s.status === 'working' || s.status === 'starting') { setTask(run, id, { status: 'in terminal', pid: null, childPid: null }); killTree(s.pid); killTree(s.childPid); }
  else setTask(run, id, { status: 'in terminal', pid: null });
  return openTerminals(run, [id], { dashboard: false, resume: !!s.sessionId || s.status !== 'planned' });
}

// ---------- collect / cleanup ----------
function cmdCollect(run) {
  const mergeWt = path.join(run.dir, 'wt', '_merge'), target = mergeBranch(run);
  if (!exists(mergeWt)) {
    const r = git(run.repo, ['worktree', 'add', '-q', ...(git(run.repo, ['rev-parse', '--verify', '-q', target]).ok ? [] : ['-b', target]), mergeWt, ...(git(run.repo, ['rev-parse', '--verify', '-q', target]).ok ? [target] : [run.base])]);
    if (!r.ok) die(`Could not create the merge worktree: ${r.err}`);
  }
  console.log(`# Fan-out results · ${run.goal}\nMerge branch: ${target}   worktree: ${mergeWt}\n`);
  const pending = [];
  for (const t of run.plan.tasks || []) {
    const s = liveState(run, t.id), wt = wtOf(run, t.id), br = branchOf(run, t.id);
    if (ACTIVE.includes(s.status)) { pending.push(t.id); console.log(`## #${t.id} ${t.title} — still ${s.status}, not merged\n`); continue; }
    if (!exists(wt)) { console.log(`## #${t.id} ${t.title} — never started\n`); continue; }
    if (git(wt, ['status', '--porcelain']).out) {
      git(wt, ['add', '-A']);
      const c = git(wt, ['commit', '-q', '-m', `fanout ${run.id}: ${t.title} (worker ${t.id})`]);
      if (!c.ok) console.log(`(could not commit leftovers of #${t.id}: ${short(c.err, 120)})`);
    }
    const resultFile = path.join(wt, '.fanout', 'result.md');
    const result = exists(resultFile) ? fs.readFileSync(resultFile, 'utf8').trim() : '(no result.md written)';
    const stat = git(run.repo, ['diff', '--shortstat', `${run.base}...${br}`]).out || 'no changes';
    const own = git(run.repo, ['rev-list', '--count', `${run.base}..${br}`]).out !== '0';   // checked after the leftovers commit
    let state;
    if (!own) state = 'nothing to merge';
    else if (git(mergeWt, ['merge-base', '--is-ancestor', br, 'HEAD']).ok) state = 'already merged';
    else {
      const m = git(mergeWt, ['merge', '--no-ff', '--no-edit', '-m', `Merge fan-out worker ${t.id}: ${t.title}`, br]);
      if (m.ok) state = 'merged';
      else {
        const files = git(mergeWt, ['diff', '--name-only', '--diff-filter=U']).out.split('\n').filter(Boolean);
        git(mergeWt, ['merge', '--abort']);
        state = `CONFLICT in ${files.join(', ') || '(see git)'}: not merged; merge ${br} by hand`;
      }
    }
    if (s.status === 'failed') console.log(`(worker ${t.id} failed; last log line: ${lastActions(run, t.id, 1)[0] || '-'})`);
    console.log(`## #${t.id} ${t.title} — ${s.status}, ${state}\n${C.dim}${agentOf(accOf(t))}·${t.account} · ${stat}${C.r}\n\n${result}\n`);
  }
  console.log(pending.length ? `Workers ${pending.join(', ')} are still running: collect again when they finish.`
    : `Next: run the project's checks in ${mergeWt}, fix what breaks there, then ask the user before pushing ${target}.`);
}

function cmdCleanup(run) {
  for (const t of run.plan.tasks || []) if (ACTIVE.includes(liveState(run, t.id).status)) stopWorker(run, t.id);
  const all = mergeBranch(run), hasAll = git(run.repo, ['rev-parse', '--verify', '-q', all]).ok;
  const mergedIn = br => hasAll && git(run.repo, ['merge-base', '--is-ancestor', br, all]).ok;
  const unmade = br => git(run.repo, ['rev-list', '--count', `${run.base}..${br}`]).out === '0';   // no commits of its own
  for (const t of run.plan.tasks || []) {
    const wt = wtOf(run, t.id), br = branchOf(run, t.id);
    if (exists(wt)) {
      if (git(wt, ['status', '--porcelain']).out) { console.log(`Kept ${wt}: it has uncommitted changes (run collect first).`); continue; }
      const r = git(run.repo, ['worktree', 'remove', '--force', wt]);     // clean; --force only drops the ignored .fanout notes
      console.log(r.ok ? `Removed ${wt}` : `Could not remove ${wt}: ${r.err}`);
    }
    if (mergedIn(br) || unmade(br)) { git(run.repo, ['branch', '-D', br]); console.log(`Deleted branch ${br}`); }
    else console.log(`Kept branch ${br}: its work is not merged into ${all}.`);
  }
  const mergeWt = path.join(run.dir, 'wt', '_merge');
  if (exists(mergeWt)) {
    if (git(mergeWt, ['status', '--porcelain']).out) console.log(`Kept ${mergeWt}: it has uncommitted changes.`);
    else { git(run.repo, ['worktree', 'remove', '--force', mergeWt]); console.log(`Removed ${mergeWt}`); }
  }
  git(run.repo, ['worktree', 'prune']);
  console.log(`Kept branch ${all} (the merged result) and the run's notes in ${run.dir}.`);
}

// ---------- commands ----------
const [cmd, ...rest] = process.argv.slice(2);
switch (cmd) {
  case 'new': {
    const goal = rest.join(' ').trim() || die('usage: fanout.js new <goal>');
    const repo = git(process.cwd(), ['rev-parse', '--show-toplevel']);
    if (!repo.ok) die('Fan-out needs a git repository: run it inside one.');
    const base = git(repo.out, ['rev-parse', 'HEAD']);
    if (!base.ok) die('The repository has no commits yet: commit once first.');
    const d = new Date(), p2 = n => String(n).padStart(2, '0');
    const slug = goal.toLowerCase().replace(/[^a-z0-9]+/g, '-').split('-').filter(Boolean).slice(0, 4).join('-') || 'task';
    let id = `${String(d.getFullYear()).slice(2)}${p2(d.getMonth() + 1)}${p2(d.getDate())}-${p2(d.getHours())}${p2(d.getMinutes())}-${slug}`;
    while (exists(path.join(RUNS, id))) id += 'x';
    const dir = path.join(RUNS, id);
    fs.mkdirSync(dir, { recursive: true });
    writeJson(path.join(dir, 'run.json'), { goal, repo: path.resolve(repo.out), base: base.out, created: Date.now() });
    const dirty = git(repo.out, ['status', '--porcelain']).out;
    console.log(`run ${id}\nfolder ${dir}\nWrite there: plan.json, brief.md, card-<id>.md (see /fanout).`);
    if (dirty) console.log('Note: the repo has uncommitted changes; workers start from the last commit and will not see them.');
    break;
  }
  case 'accounts': {
    const inst = new Set(['claude', ...Object.keys(AGENTS)].filter(n => onPath(n === 'claude' ? 'claude' : AGENTS[n].cmd)));
    console.log(`${pad('account', 16)}${pad('agent', 9)}${pad('model', 10)}${pad('5h used', 9)}${pad('7d used', 9)}note`);
    for (const a of accounts()) {
      const u = usage(a), ag = agentOf(a);
      const note = !inst.has(ag) ? 'not installed' : ag !== 'claude' ? 'usage not tracked' : !u ? 'no usage data yet'
        : u.age > 6 * 3600e3 ? `usage data ${ago(u.age)} old` : u.five != null && u.five >= 85 ? 'nearly full: avoid' : '';
      console.log(`${pad(a.name, 16)}${pad(ag, 9)}${pad(a.model || '-', 10)}${pad(u && u.five != null ? u.five + '%' : '-', 9)}${pad(u && u.seven != null ? u.seven + '%' : '-', 9)}${note}`);
    }
    break;
  }
  case 'plan': process.exit(printPlan(loadRun(runDir(rest[0]))) ? 0 : 1); break;
  case 'start': {
    const runId = ['bg', 'tabs'].includes(rest[0]) ? '' : rest[0];
    const mode = rest.find(x => x === 'bg' || x === 'tabs') || 'bg';
    const run = loadRun(runDir(runId));
    if (!printPlan(run)) die('Fix the plan first.');
    if ((run.plan.tasks || []).some(t => taskState(run, t.id).status !== 'planned') && !rest.includes('--force')) die('This run was already started. Watch it with: baton fan');
    excludeFanoutDir(run.repo);
    for (const t of run.plan.tasks) { addWorktree(run, t); setTask(run, t.id, { status: 'starting', mode }); }
    if (mode === 'bg') {
      for (const t of run.plan.tasks) spawnDetached(['run', run.id, String(t.id)]);
      console.log(`\nStarted ${run.plan.tasks.length} workers in the background. Dashboard: baton fan`);
    } else {
      console.log('\n' + openTerminals(run, run.plan.tasks.map(t => t.id), { dashboard: true, resume: false }));
    }
    console.log(`Status for the lead: node ~/.baton/fanout.js status ${run.id}   (or: wait ${run.id})`);
    break;
  }
  case 'watch': cmdWatch(loadRun(runDir(rest[0]))); break;
  case 'status': cmdStatus(loadRun(runDir(rest[0]))); break;
  case 'wait': {
    const run = loadRun(runDir(rest[0] && !/^\d+$/.test(rest[0]) ? rest[0] : ''));
    const mins = Number(rest.find(x => /^\d+$/.test(x)) || 60), end = Date.now() + mins * 60000;
    const tick = () => {
      const active = (run.plan.tasks || []).some(t => ACTIVE.includes(liveState(run, t.id).status));
      if (!active || Date.now() > end) { if (active) console.log(`Still running after ${mins} min.`); return cmdStatus(run); }
      setTimeout(tick, 10000);
    };
    tick();
    break;
  }
  case 'open': console.log(moveToTerminal(loadRun(runDir(rest[0])), rest[1] || die('usage: fanout.js open <run> <id>'))); break;
  case 'stop': stopWorker(loadRun(runDir(rest[0])), rest[1] || die('usage: fanout.js stop <run> <id>')); console.log('Stopped.'); break;
  case 'collect': cmdCollect(loadRun(runDir(rest[0]))); break;
  case 'cleanup': cmdCleanup(loadRun(runDir(rest[0]))); break;
  case 'list': {
    let runs = []; try { runs = fs.readdirSync(RUNS).filter(r => exists(path.join(RUNS, r, 'run.json'))).sort().reverse(); } catch (_) { /* none */ }
    if (!runs.length) console.log('No fan-out runs yet.');
    for (const r of runs) {
      const run = loadRun(path.join(RUNS, r)), rows = statusLines(run, false);
      console.log(`${pad(r, 40)} ${pad(rows.filter(x => x.s.status === 'done').length + '/' + rows.length + ' done', 10)} ${short(run.goal, 50)}`);
    }
    break;
  }
  case 'run': cmdRun(rest[0], rest[1], rest.slice(2)); break;
  default:
    console.log('usage: fanout.js new <goal> | accounts | plan | start [run] [bg|tabs] | watch | status | wait | open <run> <id> | stop <run> <id> | collect | cleanup | list');
}
