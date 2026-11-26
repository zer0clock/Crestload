import fs from 'node:fs';
import path from 'node:path';
import { walkFiles, root, fail, printSummary } from './lib.mjs';

const RULES = [
  { pattern: /\bfmt\.Print(?:f|ln)?\(/, label: 'fmt.Print*' },
  { pattern: /\blog\.Print(?:f|ln)?\(/, label: 'log.Print*' },
];

export function checkLogging() {
  const errors = [];
  const files = walkFiles('internal', (p) => p.endsWith('.go') && !p.endsWith('_test.go'));
  for (const relative of files) {
    const source = fs.readFileSync(path.join(root, relative), 'utf8');
    const lines = source.split(/\r?\n/);
    lines.forEach((line, index) => {
      for (const rule of RULES) {
        if (rule.pattern.test(line)) {
          fail('HARNESS-LOG-001', relative + ':' + (index + 1), 'raw log call ' + rule.label,
            'Use the injected slog.Logger; production internal code must not print directly.');
          errors.push(relative + ':' + (index + 1));
        }
      }
    });
  }
  return printSummary('logging', errors);
}
