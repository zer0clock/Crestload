import { checkDependencies } from './check-dependencies.mjs';
import { checkFileSizes } from './check-file-sizes.mjs';
import { checkLogging } from './check-logging.mjs';
import { checkNaming } from './check-naming.mjs';
import { checkDocs } from './check-docs.mjs';
import { checkCoverage } from './check-coverage.mjs';
import { checkUI } from './check-ui.mjs';

const checks = {
  dependencies: checkDependencies,
  sizes: checkFileSizes,
  logging: checkLogging,
  naming: checkNaming,
  docs: checkDocs,
  coverage: checkCoverage,
  ui: checkUI,
};

const args = process.argv.slice(2);
const onlyArg = args.find((arg) => arg.startsWith('--only='));
const only = onlyArg ? onlyArg.slice('--only='.length).split(',').filter(Boolean) : null;
const selected = only ? Object.entries(checks).filter(([name]) => only.includes(name)) : Object.entries(checks);
if (only && selected.length === 0) {
  console.error('no matching checks; available: ' + Object.keys(checks).join(', '));
  process.exit(2);
}
let failed = 0;
for (const [name, check] of selected) {
  console.log('== harness: ' + name + ' ==');
  try {
    if (check() === false) failed += 1;
  } catch (error) {
    console.error('FAIL ' + name + ': ' + (error && error.stack ? error.stack : String(error)));
    failed += 1;
  }
  console.log('');
}
if (failed > 0) {
  console.error(failed + ' harness check group(s) failed.');
  process.exit(1);
}
console.log('all harness checks passed.');
