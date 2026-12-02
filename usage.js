#!/usr/bin/env node
'use strict';
// Shows the latest 5-hour and 7-day usage of every Claude account, from the
// snapshots the status line saves in ~/.baton/usage/<name>.json.

const fs = require('fs');
const os = require('os');
const path = require('path');

const ROOT = path.join(os.homedir(), '.baton');
const norm = p => (p ? path.resolve(p).replace(/[\\/]+$/, '').toLowerCase() : '');

let accounts = [];
try { accounts = JSON.parse(fs.readFileSync(path.join(ROOT, 'accounts.json'), 'utf8').replace(/^﻿/, '')); } catch (_) {}
const flat = x => Array.isArray(x) ? x.flatMap(flat) : (x && x.value && !x.name ? flat(x.value) : (x && x.name ? [x] : []));
accounts = flat(accounts).filter(a => !a.agent || a.agent === 'claude');   // usage exists for Claude accounts only
const current = norm(process.env.CLAUDE_CONFIG_DIR);
const now = Date.now();

function ago(ms) {
  const m = Math.round(ms / 60000);
  if (m < 1) return 'just now';
  if (m < 60) return `${m}m ago`;
  const h = Math.floor(m / 60);
  return h < 48 ? `${h}h ${m % 60}m ago` : `${Math.floor(h / 24)}d ago`;
}

function until(sec) {
  const m = Math.round((sec * 1000 - now) / 60000);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  return h < 24 ? `${h}h ${m % 60}m` : `${Math.floor(h / 24)}d ${h % 24}h`;
}

function cell(w) {
  if (!w || w.used_percentage == null) return ['-', '-'];
  if (w.resets_at && w.resets_at * 1000 <= now) return ['0% (reset)', '-'];
  return [`${Math.round(w.used_percentage)}%`, w.resets_at ? until(w.resets_at) : '-'];
}

const rows = [['Account', '5h used', '5h resets in', '7d used', '7d resets in', 'Data from']];
for (const a of accounts) {
  const tag = (norm(a.dir) === current ? '* ' : '  ') + a.name;
  let snap = null;
  try { snap = JSON.parse(fs.readFileSync(path.join(ROOT, 'usage', a.name.replace(/[^\w-]/g, '_') + '.json'), 'utf8')); } catch (_) {}
  if (!snap) { rows.push([tag, 'no data yet - open this account once', '', '', '', '']); continue; }
  rows.push([tag, ...cell(snap.five_hour), ...cell(snap.seven_day), ago(now - snap.updatedAt)]);
}

const widths = rows[0].map((_, i) => Math.max(...rows.map(r => (r[i] || '').length)));
const fmt = r => r.map((c, i) => (c || '').padEnd(widths[i])).join('  ').trimEnd();
console.log(fmt(rows[0]));
console.log(widths.map(w => '-'.repeat(w)).join('  '));
rows.slice(1).forEach(r => console.log(fmt(r)));
console.log('\n* = account of this session. Numbers update while an account is in use.');
