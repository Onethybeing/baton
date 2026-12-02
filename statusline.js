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
  try { accounts = JSON.parse(fs.readFileSync(ACCOUNTS, 'utf8').replace(/^\uFEFF/, '')); } catch (_) {}
  // flatten the old Windows PowerShell 5.1 {"value": [...]} shape, keep named entries only
  const flat = x => Array.isArray(x) ? x.flatMap(flat) : (x && x.value && !x.name ? flat(x.value) : (x && x.name ? [x] : []));
  accounts = flat(accounts);
  const i = accounts.findIndex(a => norm(a.dir) === dir);
  if (i >= 0) return { name: accounts[i].name, color: COLORS[i % COLORS.length], known: true };
  return { name: dir ? path.basename(dir).replace(/^\.claude-?/, '') || 'default' : 'default', color: '37', known: false };
}

// Shell for your own status line command: bash, as Claude Code uses (Git Bash on Windows, never WSL's bash.exe).
function bashPath() {
  if (process.platform !== 'win32') return fs.existsSync('/bin/bash') ? '/bin/bash' : '';
  const candidates = [process.env.CLAUDE_CODE_GIT_BASH_PATH, 'C:\\Program Files\\Git\\bin\\bash.exe', 'C:\\Program Files (x86)\\Git\\bin\\bash.exe'];
  try {
    const git = spawnSync('where', ['git'], { encoding: 'utf8' }).stdout.split(/\r?\n/)[0].trim();
    if (git) candidates.push(path.join(path.dirname(git), '..', 'bin', 'bash.exe'));
  } catch (_) {}
  return candidates.find(p => p && fs.existsSync(p)) || '';
}

const input = fs.readFileSync(0); // statusline JSON from Claude Code
let payload = {};
try { payload = JSON.parse(input.toString('utf8')); } catch (_) {}
const { name, color, known } = accountInfo();

// Tell the baton launcher which chat this run is in (exact session ID, also after /resume inside Claude).
try {
  const run = process.env.BATON_RUN_ID;
  if (run && /^[\w-]+$/.test(run) && /^[\w-]+$/.test(payload.session_id || '')) {
    const dir = path.join(os.homedir(), '.baton', 'runs');
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(path.join(dir, run + '.txt'), payload.session_id);
  }
} catch (_) {}

// Save this account's latest rate-limit usage for /usage-all (never fails the status line).
try {
  const rl = payload.rate_limits;
  if (known && rl && (rl.five_hour || rl.seven_day)) {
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
  const bash = bashPath();
  const r = bash ? spawnSync(bash, ['-c', innerCmd], { input, env: process.env, encoding: 'utf8' })
                 : spawnSync(innerCmd, { input, env: process.env, encoding: 'utf8', shell: true });
  inner = r.stdout || '';
} else {                                   // no status line of your own: show the model name only
  inner = (payload.model || {}).display_name || '';
}
const lines = inner.replace(/\n+$/, '').split('\n');
lines[0] = prefix + (lines[0] || '');

// Limit warning: at BATON_WARN % (default 90) suggest the account with the most room left.
try {
  const rl = payload.rate_limits || {};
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
