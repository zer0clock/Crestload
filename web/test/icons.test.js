import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SafeHTML } from '../static/js/format.js';
import { hasIcon, icon, iconMarkup } from '../static/js/icons.js';

test('icon renders SafeHTML svg markup with defaults', () => {
  const markup = icon('overview');
  assert.ok(markup instanceof SafeHTML);
  assert.equal(
    String(markup),
    '<svg class="icon" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" ' +
      'stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
      '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/>' +
      '<rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>' +
      '</svg>',
  );
});

test('icon honours size/extraClass and falls back to the dot icon', () => {
  const svg = String(icon('cpu', 24, 'big'));
  assert.match(svg, /class="icon big"/);
  assert.match(svg, /width="24" height="24"/);
  assert.match(svg, /<rect x="6" y="6"/);
  const fallback = String(icon('does-not-exist', 12));
  assert.match(fallback, /width="12"/);
  assert.match(fallback, /<circle cx="12" cy="12" r="3" fill="currentColor" stroke="none"\/>/);
  assert.match(String(icon('overview', 18, '')), /class="icon"/);
});

test('iconMarkup returns a plain string and hasIcon follows the icon set', () => {
  assert.equal(typeof iconMarkup('play'), 'string');
  assert.match(iconMarkup('play', 20, 'x'), /class="icon x"/);
  assert.equal(hasIcon('play'), true);
  assert.equal(hasIcon('nope'), false);
  assert.equal(hasIcon('toString'), false);
});