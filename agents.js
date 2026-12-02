#!/usr/bin/env node
'use strict';
// Other coding agents (Codex, GitHub Copilot CLI) for baton.ps1 / baton.sh. Claude itself is handled by the shells.
//   installed                                   agents on PATH, one per line ("claude" first)
//   defaulthome <agent>                         the agent's normal config folder
//   launch <agent> <dir> <model> <effort> <mode> [prompt]
//                                               how to start it, one line each: CMD<tab>x | ENV<tab>K<tab>V | ARG<tab>x
//                                               mode: new | last | pick; '' model/effort/dir = none/default
//   handoff <folder> <from agent> <from account> [claude chat id]
//                                               writes ~/.baton/handoffs/<folder>.md, prints the prompt for the next agent

const fs = require('fs');
const os = require('os');
const path = require('path');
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
  return { title, asks: asks.slice(-5), reply: reply.slice(0, 1500) };
}

function handoff(folder, fromAgent, fromAccount, chatId) {
  const chat = fromAgent === 'claude' ? claudeChat(folder, chatId) : null;
  const out = [`# Handoff from ${fromAgent} (account: ${fromAccount})`, '', `Folder: ${folder}`, `Written: ${new Date().toISOString()}`, ''];
  if (chat) {
    out.push(`## Last chat: ${chat.title || '(untitled)'}`, '', '### Recent requests', ...chat.asks.map(a => `- ${a.replace(/\s+/g, ' ').slice(0, 400)}`), '');
    if (chat.reply) out.push('### Last reply (start)', '', chat.reply, '');
  } else if (fromAgent === 'claude') {
    out.push('No Claude chat transcript was found for this folder, so only the repository state is below.', '');
  } else {
    out.push(`The previous tool (${fromAgent}) keeps its chats in its own format, so only the repository state is below.`, '');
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
    console.log(handoff(path.resolve(a[0] || '.'), a[1] || 'claude', a[2] || '', a[3] || ''));
    break;
  default:
    console.error('usage: agents.js installed | defaulthome <agent> | launch ... | handoff ...');
    process.exit(1);
}
