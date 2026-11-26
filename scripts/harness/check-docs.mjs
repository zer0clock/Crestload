import fs from 'node:fs';
import path from 'node:path';
import { loadConfig, root, fail, printSummary } from './lib.mjs';

export function checkDocs() {
  const config = loadConfig();
  const errors = [];
  for (const relative of config.requiredDocs) {
    const absolute = path.join(root, relative);
    if (!fs.existsSync(absolute)) {
      fail('HARNESS-DOC-001', relative, 'required doc is missing',
        'Create the doc or remove it from .harness.json after an explicit decision.');
      errors.push(relative + ' missing');
    } else if (fs.readFileSync(absolute, 'utf8').trim().length < 40) {
      fail('HARNESS-DOC-001', relative, 'required doc has no project-specific content');
      errors.push(relative + ' empty');
    }
  }
  const markdown = ['AGENTS.md', 'ARCHITECTURE.md', 'README.md', ...walkMarkdown('docs')];
  for (const relative of markdown) {
    const source = fs.readFileSync(path.join(root, relative), 'utf8');
    const regex = /\[[^\]]+\]\(([^)]+)\)/g;
    let match;
    while ((match = regex.exec(source))) {
      const target = match[1].trim();
      if (!target || config.docs.ignoreLinks.some((prefix) => target.startsWith(prefix))) continue;
      const withoutAnchor = target.split('#')[0];
      if (!withoutAnchor) continue;
      if (withoutAnchor.endsWith('.md') || withoutAnchor.includes('/')) {
        const resolved = path.resolve(path.dirname(path.join(root, relative)), withoutAnchor);
        if (!fs.existsSync(resolved)) {
          fail('HARNESS-DOC-001', relative, 'broken link ' + target, 'Fix the target path or create the file.');
          errors.push(relative + ' -> ' + target);
        }
      }
    }
  }
  const architecture = fs.readFileSync(path.join(root, config.architecture), 'utf8');
  for (const layer of Object.keys(config.layers)) {
    if (!architecture.includes(layer)) {
      fail('HARNESS-DOC-001', config.architecture, 'layer missing from architecture: ' + layer,
        'Add the layer to the domain/layer tables or update .harness.json.');
      errors.push('architecture missing ' + layer);
    }
  }
  return printSummary('docs', errors);
}

function walkMarkdown(directory) {
  const out = [];
  for (const entry of fs.readdirSync(path.join(root, directory), { withFileTypes: true })) {
    if (entry.name === 'screenshots' || entry.name === 'node_modules') continue;
    const relative = path.join(directory, entry.name).split(path.sep).join('/');
    if (entry.isDirectory()) out.push(...walkMarkdown(relative));
    else if (entry.name.endsWith('.md')) out.push(relative);
  }
  return out;
}
