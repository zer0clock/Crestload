import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { loadConfig, root, fail, printSummary } from './lib.mjs';

export function checkCoverage() {
  const config = loadConfig();
  const coverage = config.coverage;
  const profilePath = path.join(root, coverage.profile);
  fs.mkdirSync(path.dirname(profilePath), { recursive: true });
  const test = spawnSync(coverage.command, {
    cwd: root,
    encoding: 'utf8',
    env: process.env,
    shell: true,
  });
  if (test.error) throw test.error;
  if (test.status !== 0) {
    console.error('coverage command failed; tests must pass before coverage is meaningful');
    if (test.stdout) console.error(test.stdout.split(/\r?\n/).slice(-40).join('\n'));
    if (test.stderr) console.error(test.stderr.split(/\r?\n/).slice(-40).join('\n'));
    fail('HARNESS-COV-001', null, 'go test -coverprofile failed', 'Fix failing tests first.', 'node scripts/harness/check-all.mjs --only=coverage');
    return false;
  }

  const errors = [];
  const exceptions = coverage.exceptions || [];
  const isException = (file) => exceptions.some((item) => file.split('\\').join('/').endsWith(item.path));
  const profile = fs.readFileSync(profilePath, 'utf8');
  const files = new Map();
  for (const line of profile.split(/\r?\n/)) {
    if (!line || line.startsWith('mode:')) continue;
    const match = line.match(/^(.*):(\d+)\.(\d+),(\d+)\.(\d+) (\d+) (\d+)$/);
    if (!match) continue;
    const file = match[1].split('\\').join('/');
    const statements = Number(match[6]);
    const count = Number(match[7]);
    const current = files.get(file) || { statements: 0, covered: 0 };
    current.statements += statements;
    if (count > 0) current.covered += statements;
    files.set(file, current);
  }
  if (files.size === 0) {
    fail('HARNESS-COV-001', null, 'coverage profile is empty', 'Check go test -coverprofile output.');
    errors.push('empty profile');
  }
  for (const [file, value] of files) {
    if (isException(file)) continue;
    const percent = value.statements === 0 ? 100 : (value.covered / value.statements) * 100;
    if (percent < coverage.thresholds.statements) {
      fail('HARNESS-COV-001', file, 'statement coverage ' + percent.toFixed(1) + '% < ' + coverage.thresholds.statements + '%',
        'Add meaningful unit tests for the uncovered statements; do not exclude or skip.');
      errors.push(file);
    }
  }

  const func = spawnSync(coverage.funcCommand, {
    cwd: root,
    encoding: 'utf8',
    env: process.env,
    shell: true,
  });
  if (func.status === 0) {
    for (const line of func.stdout.split(/\r?\n/)) {
      const match = line.match(/^(.*):(\d+):\s+([^\s]+)\s+([0-9.]+)%$/);
      if (!match) continue;
      const file = match[1].split('\\').join('/');
      if (isException(file)) continue;
      const percent = Number(match[4]);
      if (percent < coverage.thresholds.functions) {
        fail('HARNESS-COV-001', file + ':' + match[2], 'function ' + match[3] + ' ' + percent.toFixed(1) + '% < ' + coverage.thresholds.functions + '%',
          'Exercise every branch/error/return path of this function with assertions.');
        errors.push(file + ':' + match[2]);
      }
    }
  }
  if (errors.length > 0) {
    console.error('  note: Go coverprofile has no native branch metric; 100% statements + functions is the enforceable proxy.');
  }
  return printSummary('coverage', errors);
}
