// Stand-in for claude / codex / copilot in the end-to-end tests: records how it was started,
// writes a chat log like the real tool, and reports the chat id through `baton statusline`.
const fs = require('fs'), path = require('path'), { spawnSync } = require('child_process');
const [agent, ...args] = process.argv.slice(2);
const home = process.env.CLAUDE_CONFIG_DIR || process.env.CODEX_HOME || process.env.COPILOT_HOME || '';
const line = `FAKE-${agent.toUpperCase()} home=[${home ? path.basename(home) : '.claude'}] args=[${args.join(' | ')}]`;
console.log(line);
if (process.env.FAKE_LOG) fs.appendFileSync(process.env.FAKE_LOG, line + '\n');
const cwd = process.cwd();
if (agent === 'claude') {
  const i = args.indexOf('--session-id'), r = args.indexOf('--resume');
  const sid = i >= 0 ? args[i + 1] : r >= 0 ? args[r + 1] : '';
  if (sid) {
    const dir = path.join(process.env.BATON_USER_HOME, '.claude', 'projects', cwd.replace(/[^a-zA-Z0-9]/g, '-'));
    fs.mkdirSync(dir, { recursive: true });
    fs.appendFileSync(path.join(dir, sid + '.jsonl'), '{"type":"user","message":{"content":"build the login page"}}\n{"type":"ai-title","aiTitle":"Login page"}\n{"type":"assistant","message":{"content":[{"type":"text","text":"Started the login form."}]}}\n');
    spawnSync(process.env.BATON_EXE, ['statusline'], { input: JSON.stringify({ session_id: sid }), env: process.env });
  }
} else if (agent === 'codex') {
  const d = path.join(process.env.CODEX_HOME, 'sessions', '2026', '12', '03');
  fs.mkdirSync(d, { recursive: true });
  fs.writeFileSync(path.join(d, 'rollout-2026-12-03T10-00-00-abc.jsonl'), [
    JSON.stringify({ type: 'session_meta', payload: { id: 'abc', cwd } }),
    JSON.stringify({ type: 'event_msg', payload: { type: 'item_completed', item: { type: 'UserMessage', content: [{ type: 'text', text: 'add a signup button' }] } } }),
    JSON.stringify({ type: 'response_item', payload: { type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'Added the signup button.' }] } }),
  ].join('\n'));
  fs.writeFileSync(path.join(process.env.CODEX_HOME, 'session_index.jsonl'), '{"id":"abc","thread_name":"Signup button"}\n');
}
if (process.env.FAKE_WAIT) {   // stay running until Ctrl+C (tests that the tool, not baton, gets it)
  process.on('SIGINT', () => { console.log('FAKE got Ctrl+C'); process.exit(130); });
  setTimeout(() => {}, Number(process.env.FAKE_WAIT) * 1000);
}
