import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

export const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');

export function loadConfig() {
  return JSON.parse(fs.readFileSync(path.join(root, '.harness.json'), 'utf8'));
}

export function rel(file) {
  return path.relative(root, file).split(path.sep).join('/');
}

export function run(command, args = [], options = {}) {
  const result = spawnSync(command, args, {
    cwd: root,
    encoding: 'utf8',
    env: process.env,
    ...options,
  });
  if (result.error) throw result.error;
  return result;
}

export function goCommand() {
  return process.env.CRESTLOAD_GO || process.env.GO || 'go';
}

export function goListPackages() {
  const result = run(goCommand(), ['list', '-f', '{{.ImportPath}}|{{join .Imports ","}}', './...']);
  if (result.status !== 0) {
    throw new Error('go list failed:\n' + (result.stderr || result.stdout));
  }
  const packages = [];
  for (const line of result.stdout.split(/\r?\n/)) {
    if (!line.trim()) continue;
    const index = line.indexOf('|');
    const importPath = index >= 0 ? line.slice(0, index) : line;
    const imports = index >= 0 && line.slice(index + 1) ? line.slice(index + 1).split(',') : [];
    packages.push({ importPath, imports });
  }
  return packages;
}

export function walkFiles(directory, predicate) {
  const output = [];
  for (const entry of fs.readdirSync(path.join(root, directory), { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === '.git' || entry.name === 'vendor') continue;
    const relative = path.join(directory, entry.name).split(path.sep).join('/');
    if (entry.isDirectory()) output.push(...walkFiles(relative, predicate));
    else if (predicate(relative)) output.push(relative);
  }
  return output;
}

export function lineCount(relativePath) {
  const data = fs.readFileSync(path.join(root, relativePath), 'utf8');
  if (!data) return 0;
  // Size policy counts non-empty source lines so blank-line churn does not
  // move baselines; the grandfathered map was captured with this metric.
  return data.split(/\r?\n/).filter((line) => line.trim() !== '').length;
}

export function isTestFile(relativePath) {
  return relativePath.endsWith('_test.go');
}

export function fail(rule, file, message, fix, rerun = 'node scripts/harness/check-all.mjs') {
  const location = file ? file + ': ' : '';
  console.error('[' + rule + '] ' + location + message);
  if (fix) console.error('  fix: ' + fix);
  console.error('  rerun: ' + rerun);
}

export function printSummary(name, errors, warnings = []) {
  for (const warning of warnings) console.log('  warning: ' + warning);
  if (errors.length > 0) {
    console.error('FAIL ' + name + ' (' + errors.length + ' error(s))');
    return false;
  }
  console.log('PASS ' + name);
  return true;
}
