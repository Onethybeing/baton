#!/usr/bin/env node
'use strict';
// Used by install.ps1 / install.sh: points Claude Code's status line at statusline.js.
// An existing status line command is kept and shown after the account tag
// (saved to ~/.baton/statusline-inner.txt). settings.json is backed up first.

const fs = require('fs');
const os = require('os');
const path = require('path');

const home = os.homedir();
const settingsFile = path.join(home, '.claude', 'settings.json');
const innerFile = path.join(home, '.baton', 'statusline-inner.txt');
const ours = 'node ~/.baton/statusline.js';

let settings = {};
if (fs.existsSync(settingsFile)) {
  try { settings = JSON.parse(fs.readFileSync(settingsFile, 'utf8').replace(/^﻿/, '')); }
  catch (e) { console.log(`settings.json is not valid JSON, not changing it: ${e.message}`); process.exit(0); }
  fs.copyFileSync(settingsFile, settingsFile + '.bak');
}
const current = (settings.statusLine && settings.statusLine.command) || '';
if (current.includes('.baton')) { console.log('Status line already set up.'); process.exit(0); }
if (current) { fs.writeFileSync(innerFile, current + '\n'); console.log(`Kept your status line (shown after the account): ${current}`); }
settings.statusLine = { ...(settings.statusLine || {}), type: 'command', command: ours };
fs.mkdirSync(path.dirname(settingsFile), { recursive: true });
fs.writeFileSync(settingsFile, JSON.stringify(settings, null, 2) + '\n');
console.log('Status line set to show the active account (backup: settings.json.bak).');
