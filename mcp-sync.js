#!/usr/bin/env node
'use strict';
// Shares user-level MCP servers ("mcpServers" in each account's .claude.json) across all accounts.
//   node mcp-sync.js            sync: every account gets every server (union). For a server whose
//                               settings differ, the copy that changed since the last sync wins
//                               (newest file if several changed). Never deletes a server.
//   node mcp-sync.js --list     list servers and which accounts have them
//   node mcp-sync.js --remove <name>   remove a server from every account
// Only "mcpServers" is touched; every other key of .claude.json is kept as-is.

const fs = require('fs');
const os = require('os');
const path = require('path');

const ROOT = path.join(os.homedir(), '.baton');
const STATE = path.join(ROOT, 'mcp-state.json');

function readJson(file) {
  try { return JSON.parse(fs.readFileSync(file, 'utf8').replace(/^﻿/, '')); } catch (_) { return null; }
}

function accounts() {
  const flat = x => Array.isArray(x) ? x.flatMap(flat) : (x && x.value && !x.name ? flat(x.value) : (x && x.name ? [x] : []));
  return flat(readJson(path.join(ROOT, 'accounts.json')) || []).map(a => ({
    name: a.name,
    file: a.dir ? path.join(a.dir, '.claude.json') : path.join(os.homedir(), '.claude.json'),
  }));
}

function load() {
  const out = [];
  for (const a of accounts()) {
    if (!fs.existsSync(a.file)) continue;
    const json = readJson(a.file);
    if (!json || typeof json !== 'object') continue;          // unreadable: never write to it
    out.push({ ...a, json, mtime: fs.statSync(a.file).mtimeMs, servers: json.mcpServers || {} });
  }
  return out;
}

function save(acc, servers) {
  acc.json.mcpServers = servers;
  const tmp = acc.file + '.baton-tmp';
  fs.writeFileSync(tmp, JSON.stringify(acc.json, null, 2));
  fs.renameSync(tmp, acc.file);
}

const accs = load();
const state = (readJson(STATE) || {}).servers || {};
const [cmd, arg] = process.argv.slice(2);

if (cmd === '--list') {
  const names = [...new Set(accs.flatMap(a => Object.keys(a.servers)))].sort();
  if (!names.length) console.log('No user-level MCP servers.');
  for (const n of names) console.log(`${n}  (${accs.filter(a => n in a.servers).map(a => a.name).join(', ')})`);
  process.exit(0);
}

if (cmd === '--remove') {
  for (const a of accs) {
    if (arg in a.servers) { const s = { ...a.servers }; delete s[arg]; save(a, s); }
  }
  delete state[arg];
  fs.writeFileSync(STATE, JSON.stringify({ servers: state }, null, 2));
  console.log(`Removed MCP server '${arg}' from all accounts.`);
  process.exit(0);
}

// sync
if (accs.length < 2) process.exit(0);
const merged = {};
for (const name of new Set(accs.flatMap(a => Object.keys(a.servers)))) {
  const have = accs.filter(a => name in a.servers).map(a => ({ a, str: JSON.stringify(a.servers[name]) }));
  const changed = have.filter(h => h.str !== state[name]);
  const pick = (changed.length ? changed : have).sort((x, y) => y.a.mtime - x.a.mtime)[0];
  merged[name] = JSON.parse(pick.str);
}
const updated = [];
for (const a of accs) {
  const next = { ...a.servers, ...merged };                   // union; keeps key order of existing servers
  if (JSON.stringify(next) !== JSON.stringify(a.servers)) {
    try { save(a, next); updated.push(a.name); } catch (e) { console.error(`MCP sync: could not update ${a.name}: ${e.message}`); }
  }
}
fs.writeFileSync(STATE, JSON.stringify({ servers: Object.fromEntries(Object.entries(merged).map(([k, v]) => [k, JSON.stringify(v)])) }, null, 2));
if (updated.length) console.log(`  MCP servers shared to: ${updated.join(', ')}`);
