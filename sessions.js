#!/usr/bin/env node
'use strict';
// Lists recent Claude Code chats for a folder, newest first, as JSON:
//   node sessions.js <folder> [limit] [sinceMs]
//   -> [{ "id": "...", "mtime": 1733000000000, "title": "..." }, ...]
// Chats live in ~/.claude/projects/<folder with every non-alphanumeric char as '-'>/<id>.jsonl
// (shared by all accounts through baton's links). sinceMs keeps only chats changed after it.

const fs = require('fs');
const os = require('os');
const path = require('path');

const folder = process.argv[2] || process.cwd();
const limit = parseInt(process.argv[3], 10) || 6;
const since = parseInt(process.argv[4], 10) || 0;
const dir = path.join(os.homedir(), '.claude', 'projects', folder.replace(/[^a-zA-Z0-9]/g, '-'));

function lastValue(text, type, key) {
  const at = text.lastIndexOf(`{"type":"${type}"`);
  if (at < 0) return '';
  const end = text.indexOf('\n', at);
  try { return String(JSON.parse(text.slice(at, end < 0 ? undefined : end))[key] || ''); } catch (_) { return ''; }
}

function title(text) {
  const t = lastValue(text, 'custom-title', 'customTitle') || lastValue(text, 'ai-title', 'aiTitle') ||
            lastValue(text, 'last-prompt', 'lastPrompt');
  return t.replace(/\s+/g, ' ').trim() || '(untitled)';
}

let files = [];
try {
  files = fs.readdirSync(dir)
    .filter(f => f.endsWith('.jsonl'))
    .map(f => ({ f, mtime: fs.statSync(path.join(dir, f)).mtimeMs }))
    .filter(x => x.mtime > since)
    .sort((a, b) => b.mtime - a.mtime);
} catch (_) { /* no chats in this folder yet */ }

const out = [];
for (const { f, mtime } of files) {
  if (out.length >= limit) break;
  let text = '';
  try { text = fs.readFileSync(path.join(dir, f), 'utf8'); } catch (_) { continue; }
  if (!text.includes('"type":"user"')) continue;               // skip chats with no message
  out.push({ id: f.slice(0, -6), mtime: Math.round(mtime), title: title(text) });
}
if (process.argv.includes('--tsv')) {                         // for baton.sh: id <tab> mtime <tab> title
  process.stdout.write(out.map(s => `${s.id}\t${s.mtime}\t${s.title.replace(/\t/g, ' ')}`).join('\n'));
} else {
  process.stdout.write(JSON.stringify(out));
}
