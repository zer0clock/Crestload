import { loadConfig, goListPackages, fail, printSummary } from './lib.mjs';

export function checkDependencies() {
  const config = loadConfig();
  const packages = goListPackages();
  const errors = [];
  const seen = new Set();
  for (const pkg of packages) {
    const rules = config.packageRules[pkg.importPath];
    if (!rules) continue;
    seen.add(pkg.importPath);
    const allowed = new Set(rules);
    if (allowed.has('*')) continue;
    for (const imported of pkg.imports) {
      if (!imported.startsWith('crestload/')) continue;
      if (imported === pkg.importPath) continue;
      if (!allowed.has(imported)) {
        fail(
          'HARNESS-DEP-001',
          pkg.importPath,
          'forbidden import ' + imported + ' (allowed: ' + (rules.length ? rules.join(', ') : 'none') + ')',
          'Remove the import or record an explicit exception in .harness.json and ARCHITECTURE.md.'
        );
        errors.push(pkg.importPath + ' -> ' + imported);
      }
    }
  }
  for (const importPath of Object.keys(config.packageRules)) {
    if (importPath === 'crestload/cmd/crestload') continue;
    if (!seen.has(importPath)) {
      fail('HARNESS-DEP-001', importPath, 'package from packageRules was not found by go list');
      errors.push(importPath + ' missing');
    }
  }
  return printSummary('dependencies', errors);
}
