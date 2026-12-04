import { test, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { setHidden, setupDom, teardownDom } from './helpers/env.js';
import { installEcharts, removeEcharts } from './helpers/echarts.js';
import { tick } from './helpers/timers.js';
import { setTheme } from '../static/js/theme.js';
import { ChartGroup, GaugeChart, LineChart, PALETTES, chartCount } from '../static/js/chart.js';

let instances;

beforeEach(() => {
  setupDom();
  ({ instances } = installEcharts());
});

afterEach(() => {
  teardownDom();
  removeEcharts();
});

function makeHost() {
  const host = document.createElement('div');
  document.body.append(host);
  return host;
}

test('GaugeChart requires a host and renders the gauge option', () => {
  assert.throws(() => new GaugeChart(null), /host element is required/);
  const host = makeHost();
  const gauge = new GaugeChart(host, { value: 50 });
  assert.equal(instances.length, 1);
  assert.equal(host.classList.contains('gauge-canvas'), true);
  const base = instances[0].options[0].option;
  assert.equal(base.animation, false);
  assert.equal(base.series[0].type, 'gauge');
  assert.equal(base.series[0].min, 0);
  assert.equal(base.series[0].max, 100);
  assert.equal(base.series[0].progress.itemStyle.color, PALETTES.dark.muted);
  assert.equal(base.series[0].axisLine.lineStyle.color[0][0], 0.9);
  assert.equal(base.series[0].axisLine.lineStyle.color[2][1], PALETTES.dark.danger);
  assert.equal(base.series[0].detail.formatter(50), '50.0%');
  assert.equal(gauge.value, 50);
  const applied = instances[0].options[1].option;
  assert.equal(applied.series[0].progress.itemStyle.color, PALETTES.dark.accent);
  assert.deepEqual(applied.series[0].data, [{ value: 50 }]);
  assert.equal(applied.series[0].detail.formatter(), '50.0%');

  const empty = new GaugeChart(makeHost());
  assert.equal(empty.value, null);
  assert.equal(empty.instance.options[0].option.series[0].detail.formatter(), '—');
  assert.deepEqual(empty.instance.options[0].option.series[0].data, [{ value: 0 }]);
  const appliedEmpty = empty.instance.options.length > 1 ? empty.instance.options[1].option : empty.instance.options[0].option;
  assert.equal(appliedEmpty.series[0].detail.formatter(), '—');
  const tones = [
    [null, PALETTES.dark.muted],
    [90, PALETTES.dark.warn],
    [96, PALETTES.dark.danger],
    [50, PALETTES.dark.accent],
  ];
  for (const [value, expected] of tones) {
    assert.equal(empty._toneColor(value), expected);
  }
  empty.setValue('n/a');
  assert.equal(empty.value, null);
  empty._apply();
  const lastApplied = empty.instance.options[empty.instance.options.length - 1].option;
  assert.equal(lastApplied.series[0].detail.formatter(), '—');
  empty.setValue(97);
  assert.equal(empty.value, 97);
  assert.equal(empty.instance.options[empty.instance.options.length - 1].option.series[0].progress.itemStyle.color, PALETTES.dark.danger);
  gauge.destroy();
  empty.destroy();
});

test('GaugeChart pauses updates while hidden and on visibilitychange', () => {
  const gauge = new GaugeChart(makeHost());
  setHidden(true);
  assert.equal(gauge.setValue(10), gauge);
  assert.equal(gauge._dirty, true);
  assert.equal(gauge.instance.options.length, 1);
  document.dispatchEvent(new window.Event('visibilitychange'));
  assert.equal(gauge.instance.options.length, 1);
  setHidden(false);
  document.dispatchEvent(new window.Event('visibilitychange'));
  assert.equal(gauge.instance.options.length, 2);
  assert.equal(gauge._dirty, false);
  document.dispatchEvent(new window.Event('visibilitychange'));
  assert.equal(gauge.instance.options.length, 2);
  gauge.destroy();
});

test('GaugeChart rebuilds on theme change and degrades without ECharts', () => {
  const gauge = new GaugeChart(makeHost(), { value: 40 });
  const first = instances[0];
  setTheme('light');
  assert.equal(first.disposed, true);
  assert.equal(instances.length, 2);
  assert.equal(gauge._toneColor(10), PALETTES.light.accent);
  gauge.destroy();
  setTheme('dark');

  removeEcharts();
  const host = makeHost();
  const unavailable = new GaugeChart(host, { value: 5 });
  assert.equal(unavailable._unavailable, true);
  unavailable.setValue(20);
  unavailable._apply();
  unavailable._recreate();
  unavailable._onVisibility();
  unavailable.destroy();
  assert.equal(host.textContent, '');
});

test('LineChart destroy is idempotent and unregisters from the registry', async () => {
  const chart = new LineChart(makeHost(), { series: [{ key: 'v' }] });
  assert.equal(chartCount(), 1);
  chart.destroy();
  assert.equal(chartCount(), 0);
  chart.destroy();
  assert.equal(chartCount(), 0);
  await tick();
});

test('chartCount tolerates a missing window or chart registry', () => {
  const savedWindow = globalThis.window;
  delete globalThis.window;
  try {
    assert.equal(chartCount(), 0);
  } finally {
    globalThis.window = savedWindow;
  }
  delete window.__crestload;
  assert.equal(chartCount(), 0);
  window.__crestload = {};
  const chart = new LineChart(makeHost(), { series: [] });
  assert.equal(Array.isArray(window.__crestload.charts), true);
  assert.equal(chartCount(), 1);
  chart.destroy();
  window.__crestload = { charts: 'not-an-array' };
  assert.equal(chartCount(), 0);
  const other = new LineChart(makeHost(), { series: [] });
  assert.equal(chartCount(), 1);
  other.destroy();
});

test('ChartGroup adds charts and swallows destroy failures', () => {
  const errors = [];
  const original = console.error;
  console.error = (...args) => errors.push(args.join(' '));
  try {
    const group = new ChartGroup();
    assert.deepEqual(group.charts, []);
    assert.equal(group.add(null), null);
    assert.deepEqual(group.charts, []);
    const destroyed = { count: 0, destroy() { this.count += 1; } };
    assert.equal(group.add(destroyed), destroyed);
    const broken = {
      destroy() {
        throw new Error('destroy boom');
      },
    };
    group.add(broken);
    group.destroy();
    assert.equal(destroyed.count, 1);
    assert.deepEqual(group.charts, []);
    assert.match(errors.join('\n'), /chart destroy failed/);
  } finally {
    console.error = original;
  }
});
