import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SCRIPT_SAMPLES, findSample } from '../static/js/samples.js';

test('SCRIPT_SAMPLES exposes four complete, unique templates', () => {
  assert.equal(SCRIPT_SAMPLES.length, 4);
  const ids = SCRIPT_SAMPLES.map((sample) => sample.id);
  assert.equal(new Set(ids).size, ids.length);
  for (const sample of SCRIPT_SAMPLES) {
    assert.equal(typeof sample.id, 'string');
    assert.ok(sample.name.length > 0);
    assert.ok(sample.type === 'yaml' || sample.type === 'starlark');
    assert.ok(sample.description.length > 0);
    assert.ok(sample.content.length > 60);
  }
  assert.equal(SCRIPT_SAMPLES.filter((sample) => sample.type === 'yaml').length, 2);
  assert.equal(SCRIPT_SAMPLES.filter((sample) => sample.type === 'starlark').length, 2);
});

test('sample contents match the documented scenario/Starlark syntax', () => {
  const yaml = SCRIPT_SAMPLES.filter((sample) => sample.type === 'yaml').map((sample) => sample.content).join('\n');
  assert.match(yaml, /^version: 1/m);
  assert.match(yaml, /flows:/);
  assert.match(yaml, /- request:/);
  assert.match(yaml, /transaction:/);
  const starlark = SCRIPT_SAMPLES.filter((sample) => sample.type === 'starlark').map((sample) => sample.content).join('\n');
  assert.match(starlark, /add_task\("browse"/);
  assert.match(starlark, /add_vu_start\(vu_start\)/);
});

test('findSample returns a sample by id or null', () => {
  assert.equal(findSample('yaml-health').type, 'yaml');
  assert.equal(findSample('starlark-multi').type, 'starlark');
  assert.equal(findSample('missing'), null);
  assert.equal(findSample(undefined), null);
});
