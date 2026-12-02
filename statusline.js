#!/usr/bin/env node
'use strict';
// Status line wrapper: prefixes the active Claude account name to your own status line
// (the command saved in ~/.baton/statusline-inner.txt, if any). The account is found from CLAUDE_CONFIG_DIR
// (empty = the default ~/.claude account) using ~/.baton/accounts.json.

const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const INNER_FILE = path.join(os.homedir(), '.baton', 'statusline-inner.txt');
const ACCOUNTS = path.join(os.homedir(), '.baton', 'accounts.json');
const COLORS = ['34', '35', '33', '32', '36']; // blue, magenta, yellow, green, cyan

function norm(p) {
  return p ? path.resolve(p).replace(/[\\/]+$/, '').toLowerCase() : '';
}

function accountInfo() {
  const dir = norm(process.env.CLAUDE_CONFIG_DIR);
  let accounts = [];
  try { accounts = JSON.parse(fs.readFileSync(ACCOUNTS, 'utf8').replace(/^﻿/, '')); } catch (_) {}
  // flatten the old Windows PowerShell 5.1 {"value": [...]} shape, keep named entries only
  const flat = x => Array.isArray(x) ? x.flatMap(flat) : (x && x.value && !x.name ? flat(x.value) : (x && x.name ? [x] : []));
  accounts = flat(accounts);
  const i = accounts.findIndex(a => norm(a.dir) === dir);
  if (i >= 0) return { name: accounts[i].name, color: COLORS[i % COLORS.length] };
  return { name: dir ? path.basename(dir).replace(/^\.claude-?/, '') || 'default' : 'default', color: '37' };
}

const input = fs.readFileSync(0); // statusline JSON from Claude Code
const { name, color } = accountInfo();

// Save this account's latest rate-limit usage for /usage-all (never fails the status line).
try {
  const rl = JSON.parse(input.toString('utf8')).rate_limits;
  if (rl && (rl.five_hour || rl.seven_day)) {
    const dir = path.join(os.homedir(), '.baton', 'usage');
    fs.mkdirSync(dir, { recursive: true });
    const file = path.join(dir, name.replace(/[^\w-]/g, '_') + '.json');
    fs.writeFileSync(file + '.tmp', JSON.stringify({ updatedAt: Date.now(), five_hour: rl.five_hour, seven_day: rl.seven_day }));
    fs.renameSync(file + '.tmp', file);
  }
} catch (_) {}
const noColor = process.env.NO_COLOR || process.env.FORCE_COLOR === '0';
const label = `● ${name}`;
const prefix = noColor ? `${label} | ` : `\x1b[1;${color}m${label}\x1b[0m \x1b[2m|\x1b[0m `;


let inner = '';
const innerCmd = fs.existsSync(INNER_FILE) ? fs.readFileSync(INNER_FILE, 'utf8').trim() : '';
if (innerCmd) {                            // your previous status line command gets the same input
  inner = spawnSync(innerCmd, { input, env: process.env, encoding: 'utf8', shell: true }).stdout || '';
} else {                                   // no status line of your own: show the model name only
  try { inner = (JSON.parse(input.toString('utf8')).model || {}).display_name || ''; } catch (_) {}
}
const lines = inner.replace(/\n+$/, '').split('\n');
lines[0] = prefix + (lines[0] || '');

// Limit warning: at BATON_WARN % (default 90) suggest the account with the most room left.
try {
  const rl = JSON.parse(input.toString('utf8')).rate_limits || {};
  const used = Math.max(rl.five_hour ? rl.five_hour.used_percentage || 0 : 0, rl.seven_day ? rl.seven_day.used_percentage || 0 : 0);
  const warnAt = parseFloat(process.env.BATON_WARN) || 90;
  if (used >= warnAt) {
    const free = w => !w || w.used_percentage == null ? 100 : (w.resets_at && w.resets_at * 1000 <= Date.now() ? 100 : 100 - w.used_percentage);
    let best = null;
    const dir = path.join(os.homedir(), '.baton', 'usage');
    for (const f of fs.existsSync(dir) ? fs.readdirSync(dir) : []) {
      const other = f.replace(/\.json$/, '');
      if (!f.endsWith('.json') || other === name.replace(/[^\w-]/g, '_')) continue;
      try {
        const s = JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'));
        const room = Math.round(Math.min(free(s.five_hour), free(s.seven_day)));
        if (!best || room > best.room) best = { other, room };
      } catch (_) {}
    }
    const tip = best ? `switch? ${best.other} ${best.room}% free` : 'switch account? (/exit, S)';
    const seg = `⚠ ${Math.round(used)}% · ${tip}`;
    lines[lines.length - 1] += noColor ? ` | ${seg}` : ` \x1b[2m|\x1b[0m \x1b[1;${used >= 98 ? 31 : 33}m${seg}\x1b[0m`;
  }
} catch (_) {}
process.stdout.write(lines.join('\n'));
