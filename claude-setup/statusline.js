// Claude Code status line (Codex style): model effort · cwd · Context N% used · 5h N% left · weekly N% left
const fs = require('fs');
const path = require('path');
const os = require('os');

const readJson = (p) => {
  try { return JSON.parse(fs.readFileSync(p, 'utf8')); } catch { return null; }
};

// Effort: prefer what Claude Code sends on stdin, else env, else settings (project → user)
function resolveEffort(d) {
  const fromInput = d.effort_level || d.effortLevel || (d.effort && (d.effort.level || d.effort))
    || (d.model && (d.model.effort_level || d.model.effortLevel || d.model.effort));
  if (typeof fromInput === 'string' && fromInput) return fromInput;
  if (process.env.CLAUDE_CODE_EFFORT_LEVEL) return process.env.CLAUDE_CODE_EFFORT_LEVEL;

  const id = (d.model && d.model.id) || '';
  const dir = (d.workspace && d.workspace.current_dir) || d.cwd || process.cwd();
  const files = [
    path.join(dir, '.claude', 'settings.local.json'),
    path.join(dir, '.claude', 'settings.json'),
    path.join(os.homedir(), '.claude', 'settings.json'),
  ];
  for (const f of files) {
    const s = readJson(f);
    if (!s) continue;
    const ms = s.modelSettings || {};
    const key = Object.keys(ms).find((k) => k === id) || Object.keys(ms).find((k) => id && (id.startsWith(k) || k.startsWith(id)));
    if (key && ms[key] && ms[key].effortLevel) return ms[key].effortLevel;
    if (s.effortLevel) return s.effortLevel;
  }
  return '';
}

let raw = '';
process.stdin.on('data', (c) => (raw += c));
process.stdin.on('end', () => {
  let d = {};
  try { d = JSON.parse(raw); } catch {}
  const cw = d.context_window || {};
  const model = (d.model && d.model.display_name) || '?';
  const size = Number(cw.context_window_size) || 0;

  // Current context usage: prefer current_usage, else derive from used_percentage
  const cu = cw.current_usage;
  let used = cu
    ? (cu.input_tokens || 0) + (cu.cache_creation_input_tokens || 0) + (cu.cache_read_input_tokens || 0)
    : 0;
  let pct = Number(cw.used_percentage);
  if (!Number.isFinite(pct)) pct = size ? (used / size) * 100 : 0;
  if (!used && size) used = Math.round((pct / 100) * size);

  const c = (code, s) => `\x1b[${code}m${s}\x1b[0m`;
  const dim = (s) => c('2', s);

  const effort = resolveEffort(d);
  const cwd = (d.workspace && d.workspace.current_dir) || d.cwd || process.cwd();

  const head = c('1;36', model) + (effort ? ' ' + c('35', effort) : '');
  const p = Math.round(pct);
  const usedCode = p > 80 ? '31' : p >= 50 ? '33' : '32';
  const parts = [head, c('34', cwd), c(usedCode, `Context ${p}% used`)];
  const rl = d.rate_limits || {};
  const left = (label, w) => {
    const n = Math.max(0, Math.round(100 - (Number(w.used_percentage) || 0)));
    const code = n > 50 ? '32' : n >= 20 ? '33' : '31';
    return c(code, `${label} ${n}% left`);
  };
  if (rl.five_hour) parts.push(left('5h', rl.five_hour));
  if (rl.seven_day) parts.push(left('weekly', rl.seven_day));

  process.stdout.write(parts.join(dim(' · ')));
});
