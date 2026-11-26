import { loadConfig, walkFiles, rel, fail, printSummary } from './lib.mjs';

export function checkNaming() {
  const config = loadConfig();
  const errors = [];
  const goPattern = /^[a-z][a-z0-9_]*(_[a-z0-9_]+)*\.go$/;
  const jsPattern = /^[a-z][a-z0-9-]*\.(js|mjs|css)$/;
  for (const relative of walkFiles('cmd', (p) => p.endsWith('.go'))) checkGo(relative, goPattern);
  for (const relative of walkFiles('internal', (p) => p.endsWith('.go'))) checkGo(relative, goPattern);
  for (const relative of walkFiles('examples', (p) => p.endsWith('.go'))) checkGo(relative, goPattern);
  for (const relative of walkFiles('web/static/js', (p) => /\.(js|mjs)$/.test(p))) checkFile(relative, jsPattern);
  for (const relative of walkFiles('web/static', (p) => p.endsWith('.css'))) checkFile(relative, jsPattern);
  function checkGo(relative, pattern) { checkFile(relative, pattern); }
  function checkFile(relative, pattern) {
    const name = relative.split(/[\\/]/).pop();
    if (!pattern.test(name)) {
      fail('HARNESS-NAME-001', relative, 'file name does not match ' + pattern,
        'Use lowercase kebab-case for web assets and lowercase snake_case for Go files.');
      errors.push(relative);
    }
  }
  return printSummary('naming', errors);
}
