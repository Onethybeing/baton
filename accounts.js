#!/usr/bin/env node
'use strict';
// Account list helper for the macOS/Linux launcher (baton.sh). Same accounts.json as baton.ps1.
//   list                         one line per account, fields split by \x1f (empty fields keep their place):
//                                name dir model effort email('' = not logged in) folders('|'-joined) agent
//   folder-account <path>        name of the account whose folder rule covers <path> (most specific), or ''
//   add <name> [agent]           prints the new account's config dir (agent: claude, codex, copilot)
//   rename <old> <new>
//   remove <name>                prints the account's config dir to delete ('' = keep: a tool's own folder)
//   bind <name> <folder> | unbind <folder>
//   defaults <name> <model> <effort>     '=' keeps a value, '-' clears it
// Errors go to stderr with exit code 1.

const fs = require('fs');
const os = require('os');
const path = require('path');

const HOME = os.homedir();
const ROOT = path.join(HOME, '.baton');
const FILE = path.join(ROOT, 'accounts.json');
const WIN = process.platform === 'win32';
const EFFORTS = ['low', 'medium', 'high', 'xhigh', 'max'];

function fail(msg) { process.stderr.write(msg + '\n'); process.exit(1); }

function load() {
  let raw = [];
  try { raw = JSON.parse(fs.readFileSync(FILE, 'utf8').replace(/^﻿/, '')); } catch (_) {}
  const flat = x => Array.isArray(x) ? x.flatMap(flat) : (x && x.value && !x.name ? flat(x.value) : (x && x.name ? [x] : []));
  const seen = new Set(); const list = [];
  for (const a of flat(raw)) {
    const name = String(a.name).trim();
    if (!name || seen.has(name.toLowerCase())) continue;
    seen.add(name.toLowerCase());
    list.push({ name, dir: a.dir || '', model: a.model || '', effort: a.effort || '', folders: (a.folders || []).filter(Boolean).map(String), agent: a.agent || 'claude' });
  }
  if (!list.some(a => !a.dir && a.agent === 'claude')) list.unshift({ name: 'main', dir: '', model: '', effort: '', folders: [], agent: 'claude' });
  return list;
}

function save(list) {
  fs.mkdirSync(ROOT, { recursive: true });
  const tmp = FILE + '.tmp';
  fs.writeFileSync(tmp, JSON.stringify(list, null, 2) + '\n');
  fs.renameSync(tmp, FILE);
}

const TOOL_HOME = { codex: '.codex', copilot: '.copilot' };

function email(a) {
  if (a.agent !== 'claude') return a.agent;                    // other tools: show the tool name
  const cfg = a.dir || path.join(HOME, '.claude');
  const json = a.dir ? path.join(a.dir, '.claude.json') : path.join(HOME, '.claude.json');
  if (WIN && !fs.existsSync(path.join(cfg, '.credentials.json'))) return '';   // macOS keeps the login in Keychain
  try {
    const m = fs.readFileSync(json, 'utf8').match(/"emailAddress"\s*:\s*"([^"]+)"/);
    return m ? m[1] : (WIN ? 'logged in' : '');
  } catch (_) { return ''; }
}

const norm = p => { let s = path.resolve(p).replace(/[\\/]+$/, ''); return WIN ? s.toLowerCase() : s; };
const under = (p, f) => { const a = norm(p), b = norm(f); return a === b || a.startsWith(b + path.sep); };
const safe = n => String(n || '').trim().toLowerCase().replace(/[^a-z0-9_-]/g, '');
function find(list, name) { const a = list.find(x => x.name === name); if (!a) fail(`No account '${name}'.`); return a; }

const [cmd, ...args] = process.argv.slice(2);
const list = load();

switch (cmd) {
  case 'list':
    // fields split by \x1f, not tab: bash `read` merges repeated tabs, which would shift empty fields
    for (const a of list) console.log([a.name, a.dir, a.model, a.effort, email(a), a.folders.join('|'), a.agent].join('\x1f'));
    break;
  case 'folder-account': {
    let best = '', len = -1;
    for (const a of list) for (const f of a.folders) if (under(args[0], f) && f.length > len) { best = a.name; len = f.length; }
    console.log(best);
    break;
  }
  case 'add': {
    const name = safe(args[0]);
    if (!name) fail('Use letters or numbers.');
    if (list.some(a => a.name === name)) fail(`'${name}' already exists.`);
    const agent = args[1] || 'claude';
    if (agent !== 'claude' && !TOOL_HOME[agent]) fail(`Unknown agent '${agent}'.`);
    let dir;
    if (agent !== 'claude' && !list.some(a => a.agent === agent)) {
      dir = path.join(HOME, TOOL_HOME[agent]);                   // first account of a tool uses its existing login
    } else {
      // a folder no other account uses (a renamed account keeps its old folder name) and that isn't on disk yet
      const base = path.join(HOME, agent === 'claude' ? `.claude-${name}` : `.${agent}-${name}`); dir = base; let n = 1;
      while (list.some(a => a.dir && norm(a.dir) === norm(dir)) || fs.existsSync(dir)) { n++; dir = `${base}-${n}`; }
    }
    list.push({ name, dir, model: '', effort: '', folders: [], agent }); save(list); console.log(dir);
    break;
  }
  case 'rename': {
    const a = find(list, args[0]); const name = safe(args[1]);
    if (!name) fail('Use letters or numbers.');
    if (name !== a.name && list.some(x => x.name === name)) fail(`'${name}' already exists.`);
    a.name = name; save(list);
    break;
  }
  case 'remove': {
    const a = find(list, args[0]);
    if (!a.dir && a.agent === 'claude') fail(`'${a.name}' is the main account (~/.claude) and can't be deleted. You can rename it.`);
    save(list.filter(x => x !== a));
    const own = TOOL_HOME[a.agent] && norm(a.dir) === norm(path.join(HOME, TOOL_HOME[a.agent]));
    if (own) process.stderr.write(`Kept ${a.dir}: it is ${a.agent}'s own folder.\n`);
    console.log(own ? '' : a.dir);
    break;
  }
  case 'bind': {
    const a = find(list, args[0]); const f = path.resolve(args[1]);
    for (const x of list) x.folders = x.folders.filter(g => norm(g) !== norm(f));
    a.folders.push(f); save(list);
    break;
  }
  case 'unbind': {
    const removed = [];
    for (const x of list) x.folders = x.folders.filter(g => (under(args[0], g) ? (removed.push(`${g} -> ${x.name}`), false) : true));
    save(list); console.log(removed.join('\n'));
    break;
  }
  case 'defaults': {
    const a = find(list, args[0]); const [model, effort] = args.slice(1);
    if (model === '-') a.model = ''; else if (model && model !== '=') {
      if (!/^[A-Za-z0-9._\[\]-]+$/.test(model)) fail('Use a model name like opus or claude-opus-5-5 (no spaces).');
      a.model = model;
    }
    if (effort === '-') a.effort = ''; else if (effort && effort !== '=') {
      if (!EFFORTS.includes(effort)) fail(`Effort must be one of: ${EFFORTS.join(', ')}.`);
      a.effort = effort;
    }
    save(list);
    break;
  }
  default:
    fail('usage: accounts.js list|folder-account|add|rename|remove|bind|unbind|defaults ...');
}
