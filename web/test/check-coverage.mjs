#!/usr/bin/env node
// UI unit-test coverage gate for the zero-build web client.
// Runs the Node unit suite through c8 (V8 coverage), then enforces the
// thresholds from .harness.json ui.thresholds for every included JS file.
// Files listed in .harness.json ui.exceptions are reported and skipped.

import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import os from 'node:os';

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, '../..');
const config = JSON.parse(fs.readFileSync(path.join(root, '.harness.json'), 'utf8'));
const ui = config.ui || {};
const thresholds = Object.assign({ lines: 100, branches: 100, functions: 100, statements: 100 }, ui.thresholds || {});
const exceptions = Array.isArray(ui.exceptions) ? ui.exceptions : [];
const reportDir = path.join(root, '.harness', 'ui-coverage');
const summaryPath = path.join(reportDir, 'coverage-summary.json');
const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), 'crestload-ui-coverage-'));

const c8Bin = path.join(root, 'node_modules', 'c8', 'bin', 'c8.js');
if (!fs.existsSync(c8Bin)) {
  console.error('[ui-coverage] c8 is not installed; run pnpm install first');
  process.exit(2);
}

const nodeBinDir = path.dirname(process.execPath);
const env = Object.assign({}, process.env, {
  PATH: nodeBinDir + path.delimiter + (process.env.PATH || ''),
});

const testGlob = 'web/test/**/*.test.js';
const args = [
  c8Bin,
  '--all',
  '--include=web/static/js/**/*.js',
  '--exclude=web/static/vendor/**',
  '--reporter=text',
  '--reporter=json-summary',
  '--report-dir=' + reportDir,
  '--temp-directory=' + tempDir,
  process.execPath,
  '--test',
  '--test-force-exit',
  '--test-concurrency=1',
  testGlob,
];

console.log('[ui-coverage] running: node node_modules/c8/bin/c8.js --all --include="web/static/js/**/*.js" node --test --test-force-exit "' + testGlob + '"');
fs.rmSync(reportDir, { recursive: true, force: true });
const result = spawnSync(process.execPath, args, {
  cwd: root,
  env,
  encoding: 'utf8',
  stdio: 'inherit',
});
fs.rmSync(tempDir, { recursive: true, force: true });
if (result.error) {
  console.error('[ui-coverage] failed to run the test suite: ' + result.error.message);
  process.exit(2);
}
if (result.status !== 0) {
  console.error('[ui-coverage] unit tests failed; fix the tests before evaluating coverage');
  process.exit(1);
}
if (!fs.existsSync(summaryPath)) {
  console.error('[ui-coverage] coverage summary missing at ' + summaryPath);
  process.exit(2);
}

const summary = JSON.parse(fs.readFileSync(summaryPath, 'utf8'));
const isException = (file) => exceptions.some((entry) => file.split(path.sep).join('/').endsWith(String(entry.path).split('\\').join('/')));

const rows = [];
const failures = [];
const skipped = [];
for (const [file, metrics] of Object.entries(summary)) {
  if (file === 'total') continue;
  const relative = path.relative(root, file).split(path.sep).join('/');
  if (!relative.startsWith('web/static/js/')) continue;
  const row = {
    file: relative,
    lines: metrics.lines.pct,
    branches: metrics.branches.pct,
    functions: metrics.functions.pct,
    statements: metrics.statements.pct,
  };
  if (isException(relative)) {
    skipped.push(row);
    continue;
  }
  rows.push(row);
  const bad = Object.keys(thresholds).filter((key) => row[key] < thresholds[key]);
  if (bad.length > 0) failures.push({ row, bad });
}

const width = Math.max(...rows.map((row) => row.file.length), 'file'.length);
console.log('');
console.log('file'.padEnd(width) + '  lines  branch   funcs   stmts');
console.log('-'.repeat(width + 30));
for (const row of rows.sort((a, b) => a.file.localeCompare(b.file))) {
  console.log(
    row.file.padEnd(width) +
      '  ' + String(row.lines.toFixed(2)).padStart(6) +
      '  ' + String(row.branches.toFixed(2)).padStart(6) +
      '  ' + String(row.functions.toFixed(2)).padStart(6) +
      '  ' + String(row.statements.toFixed(2)).padStart(6),
  );
}
console.log('');
for (const row of skipped) {
  console.log('[ui-coverage] exception (declared in .harness.json ui.exceptions): ' + row.file);
}
if (failures.length > 0) {
  console.error('[ui-coverage] FAIL: ' + failures.length + ' file(s) below the configured thresholds');
  for (const { row, bad } of failures) {
    console.error('  ' + row.file + ': ' + bad.map((key) => key + ' ' + row[key].toFixed(2) + '% < ' + thresholds[key] + '%').join(', '));
  }
  process.exit(1);
}
console.log('[ui-coverage] PASS: ' + rows.length + ' file(s) at or above ' + JSON.stringify(thresholds) + (skipped.length ? ' (' + skipped.length + ' declared exception(s))' : ''));