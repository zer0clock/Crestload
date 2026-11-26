import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { loadConfig, root, fail, printSummary } from './lib.mjs';

export function checkUI() {
  const config = loadConfig();
  const errors = [];
  const files = walkJs();
  const node = process.env.NODE || process.execPath;
  const env = { ...process.env, PATH: path.dirname(node) + path.delimiter + (process.env.PATH || '') };
  for (const file of files) {
    const result = spawnSync(node, ['--check', file], { cwd: root, env, encoding: 'utf8' });
    if (result.status !== 0) {
      fail('HARNESS-UI-001', file, 'JavaScript syntax check failed', 'Fix the syntax error.');
      if (result.stderr) console.error(result.stderr.trim());
      errors.push(file);
    }
  }
  if (!errors.length && config.ui.testCommand) {
    const test = spawnSync(config.ui.testCommand, { cwd: root, env, shell: true, encoding: 'utf8' });
    if (test.status !== 0) {
      if (test.stdout) console.error(test.stdout.split(/\r?\n/).slice(-30).join('\n'));
      if (test.stderr) console.error(test.stderr.split(/\r?\n/).slice(-30).join('\n'));
      fail('HARNESS-UI-001', null, 'UI test command failed', 'Fix failing UI tests.', config.ui.testCommand);
      errors.push('ui tests');
    }
  }
  if (!errors.length && config.ui.coverageCommand) {
    const coverage = spawnSync(config.ui.coverageCommand, { cwd: root, env, shell: true, encoding: 'utf8' });
    if (coverage.status !== 0) {
      if (coverage.stdout) console.error(coverage.stdout.split(/\r?\n/).slice(-40).join('\n'));
      if (coverage.stderr) console.error(coverage.stderr.split(/\r?\n/).slice(-40).join('\n'));
      fail('HARNESS-UI-001', null, 'UI coverage threshold failed', 'Add tests or record a file-level exception in .harness.json.', config.ui.coverageCommand);
      errors.push('ui coverage');
    }
  }
  if (!config.ui.testCommand && !config.ui.coverageCommand) {
    console.log('  warning: UI test/coverage commands are not configured yet (init in progress).');
  }
  return printSummary('ui', errors);
}

function walkJs() {
  const out = [];
  function walk(relative) {
    const absolute = path.join(root, relative);
    for (const entry of fs.readdirSync(absolute, { withFileTypes: true })) {
      if (entry.name === 'vendor' || entry.name === 'node_modules') continue;
      const child = path.join(relative, entry.name).split(path.sep).join('/');
      if (entry.isDirectory()) walk(child);
      else if (/\.(js|mjs)$/.test(entry.name)) out.push(child);
    }
  }
  walk('web/static/js');
  if (fs.existsSync(path.join(root, 'web/test'))) walk('web/test');
  return out;
}
