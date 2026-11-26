import { test, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import {
  removeResizeObserver,
  resizeObservers,
  setHidden,
  setupDom,
  teardownDom,
} from './helpers/env.js';
import { installEcharts, latestOption, removeEcharts } from './helpers/echarts.js';
import { tick } from './helpers/timers.js';
import { setTheme } from '../static/js/theme.js';
import { LineChart, PALETTES, palette, resolveColor, seriesColor } from '../static/js/chart.js';

let echartsStub;
let instances;

beforeEach(() => {
  setupDom();
  ({ echarts: echartsStub, instances } = installEcharts());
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

test('palette helpers resolve theme colours with fallbacks', () => {
  assert.equal(palette().accent, PALETTES.dark.accent);
  assert.equal(palette('light').accent, PALETTES.light.accent);
  assert.equal(palette('weird'), PALETTES.dark);
  assert.equal(resolveColor('warn'), PALETTES.dark.warn);
  assert.equal(resolveColor('brand', 'light'), 'brand');
  assert.equal(resolveColor(null), PALETTES.dark.accent);
  assert.equal(seriesColor(0), PALETTES.dark.accent);
  assert.equal(seriesColor(9), PALETTES.dark.accent2);
  assert.equal(seriesColor(2, 'light'), PALETTES.light.warn);
  const noSeries = new LineChart(makeHost(), { series: null });
  assert.deepEqual(noSeries._seriesDefs, []);
  noSeries.destroy();
});

test('LineChart requires a host and renders the ECharts base option', () => {
  assert.throws(() => new LineChart(null), /host element is required/);
  const host = makeHost();
  const chart = new LineChart(host, {
    unit: 'pct',
    series: [
      { key: 'cpu', label: 'CPU', color: 'accent', area: true },
      { key: 'mem', label: '内存', unit: 'mb', dashed: true },
      { key: 'net', color: '#abc', area: true },
    ],
  });
  assert.equal(instances.length, 1);
  assert.equal(instances[0].host, host);
  assert.equal(instances[0].opts.renderer, 'canvas');
  assert.equal(host.classList.contains('chart-canvas'), true);
  assert.ok(host.querySelector('.chart-empty'));
  const base = instances[0].options[0].option;
  assert.equal(base.animation, false);
  assert.equal(base.backgroundColor, 'transparent');
  assert.equal(base.series[0].name, 'CPU');
  assert.equal(base.series[0].lineStyle.color, PALETTES.dark.accent);
  assert.equal(base.series[0].lineStyle.type, 'solid');
  assert.ok(base.series[0].areaStyle.color instanceof echartsStub.graphic.LinearGradient);
  assert.equal(base.series[0].areaStyle.color.stops[0].color, 'rgba(45, 212, 191, 0.24)');
  assert.equal(base.series[1].lineStyle.type, 'dashed');
  assert.equal(base.series[1].areaStyle, undefined);
  assert.equal(base.series[1].name, '内存');
  assert.equal(base.series[2].name, 'net');
  assert.equal(base.series[2].areaStyle.color.stops[0].color, '#abc');
  assert.equal(base.series[2].areaStyle.color.stops[1].color, '#abc');
  chart.destroy();
});

test('LineChart shows the unavailable note without ECharts and stays inert', async () => {
  removeEcharts();
  const host = makeHost();
  const chart = new LineChart(host);
  assert.equal(instances.length, 0);
  assert.equal(host.textContent, '图表库未加载');
  assert.equal(chart._unavailable, true);
  assert.equal(chart.setRows([{ t: 1 }]), chart);
  assert.equal(chart.appendRow({ t: 2 }), chart);
  assert.equal(chart.trimTo(10), chart);
  assert.equal(chart.setSeries([]), chart);
  chart._flush();
  chart._toggleEmpty();
  chart.setSeries(null);
  chart.setRows(null);
  chart.destroy();
  assert.equal(host.textContent, '');
});

test('LineChart setRows/appendRow/trimTo maintain sorted, deduplicated rows', async () => {
  const chart = new LineChart(makeHost(), { maxPoints: 6, series: [{ key: 'v' }] });
  chart.setRows([{ t: 3, v: 3 }, { t: 1, v: 1 }, { t: 3, v: 30 }, null, { t: 'x' }]);
  assert.deepEqual(chart.rows.map((row) => row.t), [1, 3]);
  assert.equal(chart.rows[1].v, 30);
  await tick();
  assert.equal(instances[0].options.length, 3);

  chart.appendRow({ t: 'bad' });
  chart.appendRow({ t: 2, v: 2 });
  chart.appendRow({ t: 4, v: 4 });
  chart.appendRow({ t: 5, v: 5 });
  assert.deepEqual(chart.rows.map((row) => row.t), [1, 2, 3, 4, 5]);
  chart.appendRow({ t: 5, v: 55 });
  assert.equal(chart.rows[4].v, 55);
  chart.appendRow({ t: 3, v: 33 });
  assert.deepEqual(chart.rows.map((row) => row.t), [1, 2, 3, 3, 4, 5]);
  assert.equal(chart.rows[5].v, 55);

  assert.equal(chart.trimTo(0), chart);
  assert.equal(chart.trimTo('x'), chart);
  chart.trimTo(2);
  assert.deepEqual(chart.rows.map((row) => row.t), [4, 5]);
  assert.equal(chart.rows[1].v, 55);
  assert.equal(chart.options.maxPoints, 2);
  chart.appendRow({ t: 6 });
  chart.appendRow({ t: 7 });
  assert.deepEqual(chart.rows.map((row) => row.t), [6, 7]);
  await tick();
  chart.setRows([{ t: 10 }]);
  await tick();
  assert.deepEqual(latestOption(chart.instance).series[0].data, []);
  chart.destroy();
});

test('LineChart appendRow works on an empty chart and handles duplicate-only state', () => {
  const chart = new LineChart(makeHost(), { series: [{ key: 'v' }] });
  chart.appendRow({ t: 5, v: 1 });
  assert.deepEqual(chart.rows.map((row) => row.t), [5]);
  chart.rows = [{ t: 5, v: 1 }, { t: 5, v: 2 }];
  const option = chart._dataUpdateOption();
  assert.equal(option.xAxis, undefined);
  chart.destroy();
});

test('LineChart destroy cancels a pending resize frame', async () => {
  const chart = new LineChart(makeHost(), { series: [{ key: 'v' }] });
  resizeObservers()[0].callback();
  chart.destroy();
  await tick();
  assert.equal(instances[0].resized, 0);
});

test('LineChart clamps the x axis once there are two distinct timestamps', async () => {
  const chart = new LineChart(makeHost(), { series: [{ key: 'v' }] });
  chart.setRows([{ t: 100 }]);
  await tick();
  let option = latestOption(chart.instance);
  assert.equal(option.xAxis, undefined);
  assert.deepEqual(option.series[0].data, []);
  chart.setRows([{ t: 100 }, { t: 200 }]);
  await tick();
  option = latestOption(chart.instance);
  assert.deepEqual(option.xAxis, { min: 100, max: 200 });
  chart.setRows([{ t: 100, v: 0 }, { t: 200, v: 2.5 }]);
  await tick();
  option = latestOption(chart.instance);
  assert.deepEqual(option.series[0].data, [[100, 0], [200, 2.5]]);
  chart.destroy();
});

test('LineChart renders the legend with live values', async () => {
  const legend = document.createElement('div');
  document.body.append(legend);
  const chart = new LineChart(makeHost(), {
    legendEl: legend,
    unit: 'pct',
    series: [
      { key: 'a', label: 'A', color: 'accent' },
      { key: 'b', label: 'B', color: 'accent2' },
    ],
  });
  assert.equal(legend.querySelectorAll('.chart-legend-item').length, 2);
  assert.equal(legend.querySelectorAll('.chart-legend-dot').length, 2);
  assert.equal(legend.querySelector('.chart-legend-value').textContent, '—');
  chart.setRows([{ t: 1, a: 0.25, b: 0.5 }]);
  await tick();
  const values = Array.from(legend.querySelectorAll('.chart-legend-value')).map((node) => node.textContent);
  assert.deepEqual(values, ['0.3%', '0.5%']);
  chart.destroy();

  const noValues = document.createElement('div');
  const plainLegend = new LineChart(makeHost(), { legendEl: noValues, showLastValue: false, series: [{ key: 'a' }] });
  assert.equal(noValues.querySelector('.chart-legend-value'), null);
  plainLegend.destroy();

  const emptyLegend = document.createElement('div');
  emptyLegend.innerHTML = 'old';
  const noSeries = new LineChart(makeHost(), { legendEl: emptyLegend, series: [] });
  assert.equal(emptyLegend.innerHTML, '');
  noSeries.destroy();
});

test('LineChart works without a ResizeObserver', () => {
  removeResizeObserver();
  const bare = new LineChart(makeHost(), { series: [{ key: 'v' }] });
  assert.equal(bare._resizeObserver, undefined);
  bare.destroy();
});

test('LineChart resizes through the ResizeObserver once per frame', async () => {
  const chart = new LineChart(makeHost(), { series: [{ key: 'v' }] });
  const observers = resizeObservers();
  assert.equal(observers.length, 1);
  observers[0].callback();
  observers[0].callback();
  await tick();
  assert.equal(instances[0].resized, 1);
  chart.destroy();
  assert.equal(observers[0].disconnected, true);
});

test('LineChart pauses rendering while the document is hidden', async () => {
  const chart = new LineChart(makeHost(), { series: [{ key: 'v' }] });
  setHidden(true);
  chart.setRows([{ t: 1, v: 1 }]);
  await tick();
  assert.equal(chart._dirty, true);
  assert.equal(chart.instance.options.length, 2);
  chart._flush();
  assert.equal(chart.instance.options.length, 2);
  setHidden(false);
  document.dispatchEvent(new window.Event('visibilitychange'));
  await tick();
  assert.equal(chart.instance.options.length, 3);
  assert.equal(chart._dirty, false);

  setHidden(true);
  chart._dirty = true;
  document.dispatchEvent(new window.Event('visibilitychange'));
  assert.equal(chart.instance.options.length, 3);
  document.dispatchEvent(new window.Event('visibilitychange'));
  setHidden(false);
  document.dispatchEvent(new window.Event('visibilitychange'));
  await tick();
  assert.equal(chart.instance.options.length, 4);
  assert.equal(chart._dirty, false);
  chart.destroy();
});

test('LineChart formats axes and tooltips for every unit and x mode', () => {
  const units = ['pct', 'ms', 'rate', 'mbps', 'mb', 'iops', 'count', 'weird'];
  const values = [0, 0.5, 12.34, 123.4, 1500, 25000, 2000000];
  for (const unit of units) {
    const chart = new LineChart(makeHost(), { unit, series: [{ key: 'v' }] });
    const base = chart.instance.options[0].option;
    assert.equal(base.xAxis.type, 'time');
    assert.match(base.xAxis.axisLabel.formatter(Date.parse('2026-01-02T03:04:05Z')), /^\d{2}:\d{2}:\d{2}$/);
    for (const value of values) {
      assert.equal(typeof base.yAxis.axisLabel.formatter(value), 'string');
      assert.equal(typeof base.tooltip.formatter([{ value: [1, value], color: '#fff', seriesName: 'v', seriesIndex: 0 }]), 'string');
    }
    chart.destroy();
  }
  const clock = new LineChart(makeHost(), { xMode: 'clock', xBaseMs: 1000, unit: 'ms', series: [{ key: 'v' }] });
  const base = clock.instance.options[0].option;
  assert.equal(base.xAxis.axisLabel.formatter(61000), '01:00');
  assert.equal(base.tooltip.formatter([{ value: [61000, 5], color: '#fff', seriesName: 'v<bad>', seriesIndex: 0 }]).includes('v&lt;bad&gt;'), true);
  assert.equal(clock._formatXTooltip('bad'), '');
  assert.equal(clock._formatXAxis(Number.NaN), '');
  assert.equal(base.tooltip.formatter([]), '');
  assert.equal(base.tooltip.formatter({ value: 5, color: '#fff', seriesName: 'v', seriesIndex: 0 }).includes('chart-tip'), true);
  assert.equal(clock._seriesUnit(99), 'ms');
  clock.destroy();
});

test('LineChart reacts to theme switches and setSeries by rebuilding the instance', () => {
  const legend = document.createElement('div');
  const chart = new LineChart(makeHost(), { legendEl: legend, series: [{ key: 'v', color: 'accent' }] });
  assert.equal(chart._seriesDefs.length, 1);
  const first = instances[0];
  setTheme('light');
  assert.equal(first.disposed, true);
  assert.equal(instances.length, 2);
  assert.equal(chart.instance, instances[1]);
  assert.equal(chart.instance.options[0].option.series[0].lineStyle.color, PALETTES.light.accent);
  assert.equal(legend.querySelectorAll('.chart-legend-item').length, 1);

  chart.setSeries([{ key: 'x', label: 'X' }, { key: 'y', label: 'Y' }]);
  assert.equal(instances.length, 3);
  chart.setSeries(null);
  assert.equal(instances.length, 4);
  assert.deepEqual(chart._seriesDefs, []);
  chart.setSeries([{ key: 'x', label: 'X' }, { key: 'y', label: 'Y' }]);
  assert.equal(instances.length, 5);
  assert.equal(chart.instance.options[0].option.series.length, 2);
  assert.equal(chart._seriesDefs[0].label, 'X');
  chart.destroy();
  setTheme('dark');
});

test('LineChart destroy tolerates a vanished window', () => {
  const chart = new LineChart(makeHost(), { series: [] });
  const savedWindow = globalThis.window;
  delete globalThis.window;
  try {
    chart.destroy();
  } finally {
    globalThis.window = savedWindow;
  }
});

test('LineChart theme rebuild is a no-op for destroyed/unavailable charts', () => {
  removeEcharts();
  const chart = new LineChart(makeHost());
  setTheme('light');
  chart._onThemeChange();
  chart.destroy();
  chart._onThemeChange();
  chart._recreate();
  setTheme('dark');
});
