import { loadConfig, walkFiles, lineCount, isTestFile, rel, fail, printSummary } from './lib.mjs';

export function checkFileSizes() {
  const config = loadConfig();
  const errors = [];
  const grandfathered = config.fileSizes.grandfathered || {};
  const files = [
    ...walkFiles('cmd', (p) => p.endsWith('.go')),
    ...walkFiles('internal', (p) => p.endsWith('.go')),
    ...walkFiles('examples', (p) => p.endsWith('.go')),
  ];
  for (const relative of files) {
    const test = isTestFile(relative);
    const limit = test ? config.fileSizes.testMaxLines : config.fileSizes.sourceMaxLines;
    const lines = lineCount(relative);
    const baseline = Object.prototype.hasOwnProperty.call(grandfathered, relative) ? grandfathered[relative] : null;
    if (baseline !== null) {
      if (lines > baseline) {
        fail('HARNESS-SIZE-001', relative, lines + ' lines exceeds grandfathered baseline ' + baseline + ' (limit ' + limit + ')',
          'Do not grow a grandfathered file; move new code/tests into a new file under ' + limit + ' lines.');
        errors.push(relative);
      }
      continue;
    }
    if (lines > limit) {
      fail('HARNESS-SIZE-001', relative, lines + ' lines > ' + limit + ' line limit',
        'Split the file by responsibility; tests should stay under ' + limit + ' lines.');
      errors.push(relative);
    }
  }
  return printSummary('file-sizes', errors);
}
