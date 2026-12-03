#!/usr/bin/env node
'use strict';
// Other coding agents (Codex, GitHub Copilot CLI) for baton.ps1 / baton.sh. Claude itself is handled by the shells.
//   installed                                   agents on PATH, one per line ("claude" first)
//   defaulthome <agent>                         the agent's normal config folder
//   launch <agent> <dir> <model> <effort> <mode> [prompt]
//                                               how to start it, one line each: CMD<tab>x | ENV<tab>K<tab>V | ARG<tab>x
//                                               mode: new | last | pick; '' model/effort/dir = none/default
//   handoff <folder> <from agent> <from account> [claude chat id] [from account folder]
//                                               writes ~/.baton/handoffs/<folder>.md, prints the prompt for the next agent.
//                                               Claude: the given chat. Codex / Copilot: their newest chat in <folder>,
//                                               read from their own logs in the account folder ('' = the tool's default).

const fs = require('fs');
const os = require('os');
const path = require('path');
const zlib = require('zlib');
const { spawnSync } = require('child_process');

const HOME = os.homedir();
const AGENTS = {
  codex: {
    cmd: 'codex', homeEnv: 'CODEX_HOME', home: '.codex',
    new: p => (p ? [p] : []), last: () => ['resume', '--last'], pick: () => ['resume'],
    model: m => ['--model', m], effort: e => ['-c', `model_reasoning_effort="${e}"`],
  },
  copilot: {
    cmd: 'copilot', homeEnv: 'COPILOT_HOME', home: '.copilot',
    new: p => (p ? ['-i', p] : []), last: () => ['--continue'], pick: () => ['--resume'],
    model: m => ['--model', m], effort: e => ['--reasoning-effort', e],
  },
};

function onPath(cmd) {
  const finder = process.platform === 'win32' ? 'where' : 'which';
  try { return spawnSync(finder, [cmd], { encoding: 'utf8' }).status === 0; } catch (_) { return false; }
}

function git(cwd, args) {
  try {
    const r = spawnSync('git', args, { cwd, encoding: 'utf8' });
    return r.status === 0 ? r.stdout.trim() : '';
  } catch (_) { return ''; }
}

const samePath = (a, b) => {
  const n = x => path.resolve(x).replace(/[\\/]+$/, '');
  return process.platform === 'win32' ? n(a).toLowerCase() === n(b).toLowerCase() : n(a) === n(b);
};
const isAsk = t => !!t.trim() && !t.trimStart().startsWith('<');
const summary = (title, asks, reply) => ({ title, asks: asks.slice(-5), reply: reply.slice(0, 1500) });

function* jsonl(text) {
  for (const line of text.split('\n')) {
    if (!line.trim()) continue;
    try { yield JSON.parse(line); } catch (_) { /* skip a damaged line */ }
  }
}

// Codex stores chats compressed (.jsonl.zst); Node 22.15+ can read them, older Node skips those files.
function readLog(file) {
  const raw = fs.readFileSync(file);
  if (!file.endsWith('.zst')) return raw.toString('utf8');
  return zlib.zstdDecompressSync ? zlib.zstdDecompressSync(raw).toString('utf8') : '';
}

function walk(dir, re, out = []) {
  let entries;
  try { entries = fs.readdirSync(dir, { withFileTypes: true }); } catch (_) { return out; }
  for (const e of entries) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) walk(p, re, out); else if (re.test(e.name)) out.push(p);
  }
  return out;
}

// Newest Codex chat started in <folder>: <home>/sessions/YYYY/MM/DD/rollout-<time>-<id>.jsonl[.zst].
function codexChat(folder, home) {
  const files = walk(path.join(home, 'sessions'), /^rollout-.*\.jsonl(\.zst)?$/)
    .sort((a, b) => path.basename(b).localeCompare(path.basename(a)))      // names start with the time
    .slice(0, 50);
  for (const f of files) {
    let text; try { text = readLog(f); } catch (_) { continue; }
    let cwd = '', id = '', reply = ''; const items = [], events = [];
    for (const o of jsonl(text)) {
      const p = o.payload || {};
      if (o.type === 'session_meta') { cwd = p.cwd || cwd; id = p.id || p.session_id || id; }
      else if (o.type === 'event_msg' && p.type === 'item_completed' && p.item && p.item.type === 'UserMessage') {
        const t = (p.item.content || []).filter(c => c && c.type === 'text').map(c => c.text).join('\n');
        if (isAsk(t)) items.push(t.trim());
      } else if (o.type === 'event_msg' && p.type === 'user_message' && typeof p.message === 'string') {
        if (isAsk(p.message)) events.push(p.message.trim());                 // older Codex versions
      } else if (o.type === 'response_item' && p.type === 'message' && p.role === 'assistant') {
        const t = (p.content || []).filter(c => c && c.type === 'output_text').map(c => c.text).join('\n');
        if (t.trim()) reply = t.trim();
      }
    }
    if (!cwd || !samePath(cwd, folder)) continue;
    let title = '';
    try {
      for (const o of jsonl(fs.readFileSync(path.join(home, 'session_index.jsonl'), 'utf8')))
        if (o.id === id && o.thread_name) title = o.thread_name;                 // last rename wins
    } catch (_) { /* no index */ }
    return { ...summary(title, items.length ? items : events, reply), id };
  }
  return null;
}

// Newest Copilot chat started in <folder>: <home>/session-state/<id>/events.jsonl.
function copilotChat(folder, home) {
  const root = path.join(home, 'session-state');
  let files;
  try { files = fs.readdirSync(root).map(d => path.join(root, d, 'events.jsonl')).filter(f => fs.existsSync(f)); } catch (_) { return null; }
  const mtime = f => { try { return fs.statSync(f).mtimeMs; } catch (_) { return -1; } };   // deleted meanwhile: skip
  files = files.map(f => [f, mtime(f)]).filter(x => x[1] >= 0).sort((a, b) => b[1] - a[1]).slice(0, 50).map(x => x[0]);
  for (const f of files) {
    let text; try { text = fs.readFileSync(f, 'utf8'); } catch (_) { continue; }
    let cwd = '', reply = ''; const asks = [];
    for (const o of jsonl(text)) {
      const d = o.data || {};
      if ((o.type === 'session.start' || o.type === 'session.resume') && d.context && d.context.cwd) cwd = d.context.cwd;
      else if (o.type === 'user.message' && typeof d.content === 'string' && isAsk(d.content)) asks.push(d.content.trim());
      else if (o.type === 'assistant.message' && typeof d.content === 'string' && d.content.trim()) reply = d.content.trim();
    }
    if (!cwd || !samePath(cwd, folder)) continue;
    let title = '';
    try {
      const m = fs.readFileSync(path.join(path.dirname(f), 'workspace.yaml'), 'utf8').match(/^(?:name|title|summary):[ \t]*(.+)$/m);
      if (m) title = m[1].trim().replace(/^['"]|['"]$/g, '');
    } catch (_) { /* no workspace file */ }
    return { ...summary(title, asks, reply), id: path.basename(path.dirname(f)) };
  }
  return null;
}

// Recent requests, last reply and title of a Claude chat, from its transcript.
function claudeChat(folder, id) {
  const file = path.join(HOME, '.claude', 'projects', folder.replace(/[^a-zA-Z0-9]/g, '-'), `${id}.jsonl`);
  if (!id || !fs.existsSync(file)) return null;
  const asks = []; let reply = ''; let title = '';
  for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
    let o; try { o = JSON.parse(line); } catch (_) { continue; }
    if (o.type === 'ai-title' || o.type === 'custom-title') title = o.aiTitle || o.customTitle || title;
    const c = o.message && o.message.content;
    const text = typeof c === 'string' ? c : Array.isArray(c) ? c.filter(p => p && p.type === 'text').map(p => p.text).join('\n') : '';
    if (!text.trim()) continue;
    if (o.type === 'user' && !o.isMeta && !text.trimStart().startsWith('<')) asks.push(text.trim());
    if (o.type === 'assistant') reply = text.trim();
  }
  return summary(title, asks, reply);
}

function handoff(folder, fromAgent, fromAccount, chatId, fromDir) {
  const home = fromDir || (AGENTS[fromAgent] ? path.join(HOME, AGENTS[fromAgent].home) : '');
  let chat = null;
  try {
    chat = fromAgent === 'claude' ? claudeChat(folder, chatId)
      : fromAgent === 'codex' ? codexChat(folder, home)
      : fromAgent === 'copilot' ? copilotChat(folder, home) : null;
  } catch (_) { chat = null; }                                             // a log we can't read: repo state only
  const out = [`# Handoff from ${fromAgent} (account: ${fromAccount})`, '', `Folder: ${folder}`, `Written: ${new Date().toISOString()}`, ''];
  if (chat) {
    out.push(`## Last ${fromAgent} chat: ${chat.title || "(untitled)"}`, '', '### Recent requests', ...chat.asks.map(a => `- ${a.replace(/\s+/g, ' ').slice(0, 400)}`), '');
    if (chat.reply) out.push('### Last reply (start)', '', chat.reply, '');
  } else {
    out.push(`No ${fromAgent} chat was found for this folder, so only the repository state is below.`, '');
  }
  const status = git(folder, ['status', '--short']);
  if (git(folder, ['rev-parse', '--is-inside-work-tree']) === 'true') {
    out.push('## Repository state', '', '### Changed files (git status)', '```', status.split('\n').slice(0, 40).join('\n') || '(clean)', '```', '');
    out.push('### Diff size', '```', git(folder, ['diff', '--stat']) || '(none)', '```', '');
    out.push('### Recent commits', '```', git(folder, ['log', '--oneline', '-5']) || '(none)', '```', '');
  }
  const dir = path.join(HOME, '.baton', 'handoffs');
  fs.mkdirSync(dir, { recursive: true });
  const file = path.join(dir, `${folder.replace(/[^a-zA-Z0-9]/g, '-').replace(/^-+/, '')}.md`);
  fs.writeFileSync(file, out.join('\n'));
  return `Continue the work in this folder. Read the handoff notes from the previous coding agent first: ${file}`;
}

// Newest chat of an agent in <folder> (used by fanout.js to resume a worker): { id, title, asks, reply } or null.
function lastChat(agent, home, folder) {
  try { return agent === 'codex' ? codexChat(folder, home) : agent === 'copilot' ? copilotChat(folder, home) : null; } catch (_) { return null; }
}

module.exports = { AGENTS, HOME, lastChat, onPath };
if (require.main !== module) return;

// '-' means empty: Windows PowerShell 5.1 drops empty-string arguments, which would shift the others.
const [cmd, ...a] = process.argv.slice(2).map(x => (x === '-' ? '' : x));
switch (cmd) {
  case 'installed':
    console.log(['claude', ...Object.keys(AGENTS)].filter(n => onPath(n === 'claude' ? 'claude' : AGENTS[n].cmd)).join('\n'));
    break;
  case 'defaulthome': {
    const ag = AGENTS[a[0]];
    console.log(ag ? path.join(HOME, ag.home) : path.join(HOME, '.claude'));
    break;
  }
  case 'launch': {
    const [name, dir, model, effort, mode, prompt] = a;
    const ag = AGENTS[name];
    if (!ag) { console.error(`Unknown agent '${name}'.`); process.exit(1); }
    const args = [...(model ? ag.model(model) : []), ...(effort ? ag.effort(effort) : []),
                  ...(mode === 'last' ? ag.last() : mode === 'pick' ? ag.pick() : ag.new(prompt || ''))];
    const lines = [`CMD\t${ag.cmd}`, `ENV\t${ag.homeEnv}\t${dir || path.join(HOME, ag.home)}`, ...args.map(x => `ARG\t${x}`)];
    console.log(lines.join('\n'));
    break;
  }
  case 'handoff':
    console.log(handoff(path.resolve(a[0] || '.'), a[1] || 'claude', a[2] || '', a[3] || '', a[4] || ''));
    break;
  default:
    console.error('usage: agents.js installed | defaulthome <agent> | launch ... | handoff ...');
    process.exit(1);
}
