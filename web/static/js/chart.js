// ECharts 6 wrapper for the zero-build UI.
//
// Rules implemented here:
//  - realtime charts never animate;
//  - data updates call setOption({ series }) only, never rebuild the option tree;
//  - theme switches dispose + re-create the instance (required for colors);
//  - ResizeObserver keeps canvases sized to their containers;
//  - rendering pauses while the document is hidden and flushes on return;
//  - every instance is disposed on page teardown.

import { escapeHTML, fmtClock, fmtInt, fmtMs, fmtNum, fmtPctValue, fmtTime } from './format.js';
import { getTheme, onThemeChange } from './theme.js';

export const PALETTES = {
  dark: {
    accent: '#2DD4BF',
    accent2: '#60A5FA',
    ok: '#34D399',
    warn: '#FBBF24',
    danger: '#FB7185',
    violet: '#A78BFA',
    cyan: '#22D3EE',
    muted: '#94A3B8',
    text: '#E6EFF7',
    mutedText: '#8FA3B8',
    grid: 'rgba(148, 163, 184, 0.12)',
    axis: 'rgba(148, 163, 184, 0.24)',
    surface: '#0F1722',
    border: 'rgba(148, 163, 184, 0.24)',
  },
  light: {
    accent: '#0F766E',
    accent2: '#2563EB',
    ok: '#059669',
    warn: '#B45309',
    danger: '#DC2626',
    violet: '#7C3AED',
    cyan: '#0891B2',
    muted: '#64748B',
    text: '#0F172A',
    mutedText: '#64748B',
    grid: '#E2E8F0',
    axis: '#CBD5E1',
    surface: '#FFFFFF',
    border: '#E2E8F0',
  },
};

const SERIES_COLOR_KEYS = ['accent', 'accent2', 'warn', 'danger', 'violet', 'cyan', 'ok', 'muted'];

export function palette(theme = getTheme()) {
  return PALETTES[theme] || PALETTES.dark;
}

export function resolveColor(key, theme = getTheme()) {
  if (!key) return palette(theme).accent;
  const colors = palette(theme);
  return colors[key] || key;
}

export function seriesColor(index, theme = getTheme()) {
  return palette(theme)[SERIES_COLOR_KEYS[index % SERIES_COLOR_KEYS.length]];
}

function chartRegistry() {
  if (typeof window === 'undefined') return null;
  window.__gostress = window.__gostress || { charts: [] };
  if (!Array.isArray(window.__gostress.charts)) window.__gostress.charts = [];
  return window.__gostress;
}

function unregisterChart(chart) {
  const registry = chartRegistry();
  if (!registry) return;
  const index = registry.charts.indexOf(chart);
  if (index >= 0) registry.charts.splice(index, 1);
}

function compactNumber(value) {
  const abs = Math.abs(value);
  if (abs >= 1000000) return fmtNum(value / 1000000, 1) + 'M';
  if (abs >= 10000) return fmtNum(value / 1000, 0) + 'k';
  if (abs >= 1000) return fmtNum(value / 1000, 1) + 'k';
  return fmtNum(value, abs >= 100 ? 0 : 1);
}

const VALUE_FORMATTERS = {
  pct: (value) => fmtPctValue(value, 1),
  ms: (value) => fmtMs(value),
  rate: (value) => fmtNum(value, value >= 100 ? 0 : 1),
  mbps: (value) => fmtNum(value, value >= 10 ? 1 : 2) + ' MB/s',
  mb: (value) => fmtNum(value, value >= 100 ? 0 : 1) + ' MB',
  iops: (value) => fmtInt(value),
  count: (value) => fmtInt(value),
};

const AXIS_FORMATTERS = {
  pct: (value) => Math.round(value) + '%',
  ms: (value) => (value >= 1000 ? fmtNum(value / 1000, 1) + 's' : Math.round(value) + 'ms'),
  rate: (value) => compactNumber(value),
  mbps: (value) => compactNumber(value),
  mb: (value) => compactNumber(value),
  iops: (value) => compactNumber(value),
  count: (value) => compactNumber(value),
};

function formatValue(unit, value) {
  const fn = VALUE_FORMATTERS[unit] || VALUE_FORMATTERS.count;
  return fn(Number(value) || 0);
}

function normalizeRows(rows) {
  if (!Array.isArray(rows)) return [];
  const sorted = rows.filter((row) => row && Number.isFinite(row.t)).slice().sort((a, b) => a.t - b.t);
  const out = [];
  let lastT = null;
  for (const row of sorted) {
    if (lastT !== null && row.t === lastT) {
      out[out.length - 1] = row;
      continue;
    }
    out.push(row);
    lastT = row.t;
  }
  return out;
}

function resolveSeriesDefs(defs, theme) {
  const list = Array.isArray(defs) ? defs : [];
  return list.map((def, index) => ({
    key: String(def.key),
    label: String(def.label || def.key),
    color: resolveColor(def.color || SERIES_COLOR_KEYS[index % SERIES_COLOR_KEYS.length], theme),
    area: Boolean(def.area),
    dashed: Boolean(def.dashed),
    unit: def.unit || '',
  }));
}

function ensureEcharts(host) {
  if (typeof window === 'undefined' || !window.echarts) {
    if (host) {
      host.textContent = '';
      const note = document.createElement('div');
      note.className = 'chart-unavailable';
      note.textContent = '图表库未加载';
      host.append(note);
    }
    return false;
  }
  return true;
}

/** Time-series line/area chart backed by ECharts. */
export class LineChart {
  constructor(host, options = {}) {
    if (!host) throw new Error('LineChart: host element is required');
    this.host = host;
    this.options = Object.assign(
      {
        unit: 'count',
        xMode: 'wall',
        xBaseMs: 0,
        series: [],
        yMin: 0,
        yMax: undefined,
        maxPoints: 900,
        ariaLabel: '趋势图',
        emptyText: '暂无数据',
        legendEl: null,
        showLastValue: true,
      },
      options,
    );
    this.rows = [];
    this.instance = null;
    this._destroyed = false;
    this._unavailable = false;
    this._dirty = false;
    this._raf = 0;
    this._resizeRaf = 0;
    this._theme = getTheme();
    this._seriesDefs = resolveSeriesDefs(this.options.series, this._theme);
    this._legendValueNodes = [];
    this._offTheme = onThemeChange(() => this._onThemeChange());
    this._onVisibility = () => {
      if (!document.hidden && this._dirty) this._flush();
    };
    document.addEventListener('visibilitychange', this._onVisibility);
    this._setupResize();
    this._init();
    this._renderLegend();
    const registry = chartRegistry();
    if (registry) registry.charts.push(this);
  }

  _setupResize() {
    if (typeof ResizeObserver === 'function') {
      this._resizeObserver = new ResizeObserver(() => {
        if (this._resizeRaf) return;
        this._resizeRaf = requestAnimationFrame(() => {
          this._resizeRaf = 0;
          if (this.instance && !this._destroyed) this.instance.resize();
        });
      });
      this._resizeObserver.observe(this.host);
    }
  }

  _init() {
    this._unavailable = !ensureEcharts(this.host);
    if (this._unavailable) return;
    this.host.classList.add('chart-canvas');
    this.instance = window.echarts.init(this.host, null, { renderer: 'canvas' });
    this.instance.setOption(this._baseOption());
    this.instance.setOption(this._dataUpdateOption());
    this._toggleEmpty();
    this._updateLegend();
  }

  _baseOption() {
    const colors = palette(this._theme);
    const unit = this.options.unit;
    const axisFormatter = AXIS_FORMATTERS[unit] || AXIS_FORMATTERS.count;
    const self = this;
    return {
      animation: false,
      backgroundColor: 'transparent',
      textStyle: { fontFamily: 'inherit', color: colors.mutedText },
      grid: { left: 48, right: 14, top: 16, bottom: 24 },
      tooltip: {
        trigger: 'axis',
        confine: true,
        backgroundColor: colors.surface,
        borderColor: colors.border,
        borderWidth: 1,
        padding: [8, 10],
        textStyle: { color: colors.text, fontSize: 11.5 },
        axisPointer: { type: 'line', lineStyle: { color: colors.axis, width: 1, type: 'dashed' } },
        formatter(params) {
          const list = Array.isArray(params) ? params : [params];
          if (!list.length) return '';
          const first = list[0];
          const xValue = first.value && Array.isArray(first.value) ? first.value[0] : first.axisValue;
          let html = '<div class="chart-tip-time">' + escapeHTML(self._formatXTooltip(xValue)) + '</div>';
          for (const item of list) {
            const raw = item.value && Array.isArray(item.value) ? item.value[1] : item.value;
            html +=
              '<div class="chart-tip-row"><span class="chart-tip-dot" style="background:' +
              escapeHTML(item.color) +
              '"></span><span class="chart-tip-label">' +
              escapeHTML(item.seriesName) +
              '</span><b class="chart-tip-value">' +
              escapeHTML(formatValue(self._seriesUnit(item.seriesIndex), raw)) +
              '</b></div>';
          }
          return html;
        },
      },
      legend: { show: false },
      xAxis: {
        type: 'time',
        boundaryGap: false,
        axisLine: { lineStyle: { color: colors.axis } },
        axisTick: { show: false },
        axisLabel: {
          color: colors.mutedText,
          fontSize: 10,
          hideOverlap: true,
          formatter: (value) => self._formatXAxis(value),
        },
        splitLine: { show: false },
      },
      yAxis: {
        type: 'value',
        min: this.options.yMin,
        max: this.options.yMax,
        splitNumber: 4,
        axisLine: { show: false },
        axisTick: { show: false },
        axisLabel: { color: colors.mutedText, fontSize: 10, formatter: axisFormatter },
        splitLine: { lineStyle: { color: colors.grid } },
      },
      series: this._seriesDefs.map((def) => ({
        name: def.label,
        type: 'line',
        showSymbol: false,
        smooth: false,
        animation: false,
        silent: false,
        lineStyle: { width: 1.7, color: def.color, type: def.dashed ? 'dashed' : 'solid' },
        itemStyle: { color: def.color },
        areaStyle: def.area
          ? {
              opacity: 1,
              color: new window.echarts.graphic.LinearGradient(0, 0, 0, 1, [
                { offset: 0, color: hexWithAlpha(def.color, 0.24) },
                { offset: 1, color: hexWithAlpha(def.color, 0.01) },
              ]),
            }
          : undefined,
        emphasis: { disabled: true },
        data: [],
      })),
    };
  }

  _seriesUnit(index) {
    const def = this._seriesDefs[index];
    return (def && def.unit) || this.options.unit;
  }

  _formatXAxis(value) {
    const time = Number(value);
    if (!Number.isFinite(time)) return '';
    if (this.options.xMode === 'clock') {
      return fmtClock((time - this.options.xBaseMs) / 1000);
    }
    return fmtTime(time);
  }

  _formatXTooltip(value) {
    const time = Number(value);
    if (!Number.isFinite(time)) return '';
    if (this.options.xMode === 'clock') {
      return fmtClock((time - this.options.xBaseMs) / 1000);
    }
    return fmtTime(time);
  }

  _seriesData() {
    const defs = this._seriesDefs;
    const rows = this.rows;
    return defs.map((def) => ({
      data: rows
        .map((row) => {
          const value = row[def.key];
          if (value === null || value === undefined || !Number.isFinite(Number(value))) return null;
          return [row.t, Number(value)];
        })
        .filter(Boolean),
    }));
  }

  /**
   * Data-only update payload. The x axis is clamped to the sampled time range so
   * ECharts never emits ticks before the run started (which would format as "—").
   */
  _dataUpdateOption() {
    const rows = this.rows;
    const payload = { series: this._seriesData() };
    if (rows.length >= 2) {
      const first = rows[0].t;
      const last = rows[rows.length - 1].t;
      if (last > first) payload.xAxis = { min: first, max: last };
    }
    return payload;
  }

  _renderLegend() {
    const target = this.options.legendEl;
    if (!target) return;
    this._legendValueNodes = [];
    if (this._seriesDefs.length === 0) {
      target.innerHTML = '';
      return;
    }
    const fragment = document.createDocumentFragment();
    for (const def of this._seriesDefs) {
      const item = document.createElement('span');
      item.className = 'chart-legend-item';
      const dot = document.createElement('span');
      dot.className = 'chart-legend-dot';
      dot.style.background = def.color;
      const label = document.createElement('span');
      label.className = 'chart-legend-label';
      label.textContent = def.label;
      item.append(dot, label);
      if (this.options.showLastValue) {
        const value = document.createElement('b');
        value.className = 'chart-legend-value';
        value.textContent = '—';
        item.append(value);
        this._legendValueNodes.push({ node: value, def });
      }
      fragment.append(item);
    }
    target.replaceChildren(fragment);
  }

  _updateLegend() {
    if (this._legendValueNodes.length === 0) return;
    const last = this.rows.length ? this.rows[this.rows.length - 1] : null;
    for (const entry of this._legendValueNodes) {
      const raw = last ? last[entry.def.key] : undefined;
      const has = raw !== null && raw !== undefined && Number.isFinite(Number(raw));
      entry.node.textContent = has ? formatValue(this._seriesUnit(this._seriesDefs.indexOf(entry.def)), raw) : '—';
    }
  }

  _toggleEmpty() {
    if (this._unavailable) return;
    let empty = this.host.querySelector(':scope > .chart-empty');
    const shouldShow = this.rows.length === 0;
    if (shouldShow) {
      if (!empty) {
        empty = document.createElement('div');
        empty.className = 'chart-empty';
        empty.textContent = this.options.emptyText;
        this.host.append(empty);
      }
      empty.hidden = false;
    } else if (empty) {
      empty.hidden = true;
    }
  }

  _onThemeChange() {
    this._theme = getTheme();
    this._recreate();
  }

  _recreate() {
    if (this._destroyed || this._unavailable) return;
    if (this.instance) {
      this.instance.dispose();
      this.instance = null;
    }
    this._seriesDefs = resolveSeriesDefs(this.options.series, this._theme);
    this._init();
    this._renderLegend();
  }

  setSeries(series) {
    this.options.series = Array.isArray(series) ? series : [];
    if (this._unavailable) return this;
    this._seriesDefs = resolveSeriesDefs(this.options.series, this._theme);
    this._recreate();
    this._renderLegend();
    return this;
  }

  setRows(rows) {
    this.rows = normalizeRows(rows).slice(-this.options.maxPoints);
    this._dirty = true;
    if (!document.hidden) this._schedule();
    return this;
  }

  appendRow(row) {
    if (!row || !Number.isFinite(row.t)) return this;
    const rows = this.rows;
    const last = rows.length ? rows[rows.length - 1] : null;
    if (last && row.t < last.t) {
      rows.push(row);
      rows.sort((a, b) => a.t - b.t);
    } else if (last && row.t === last.t) {
      rows[rows.length - 1] = Object.assign({}, last, row);
    } else {
      rows.push(row);
    }
    if (rows.length > this.options.maxPoints) rows.splice(0, rows.length - this.options.maxPoints);
    this._dirty = true;
    if (!document.hidden) this._schedule();
    return this;
  }

  /** Limit the retained history (e.g. the 1m/5m/15m host window). */
  trimTo(count) {
    const limit = Number(count);
    if (!Number.isFinite(limit) || limit <= 0) return this;
    this.options.maxPoints = limit;
    if (this.rows.length > limit) {
      this.rows = this.rows.slice(this.rows.length - limit);
      this._dirty = true;
      if (!document.hidden) this._schedule();
    }
    return this;
  }

  _schedule() {
    if (this._raf || this._destroyed) return;
    this._raf = requestAnimationFrame(() => {
      this._raf = 0;
      this._flush();
    });
  }

  _flush() {
    if (this._destroyed || this._unavailable || !this.instance) return;
    if (document.hidden) {
      this._dirty = true;
      return;
    }
    this.instance.setOption(this._dataUpdateOption(), { lazyUpdate: true });
    this._dirty = false;
    this._updateLegend();
    this._toggleEmpty();
  }

  destroy() {
    this._destroyed = true;
    if (this._raf) cancelAnimationFrame(this._raf);
    if (this._resizeRaf) cancelAnimationFrame(this._resizeRaf);
    if (this._resizeObserver) this._resizeObserver.disconnect();
    document.removeEventListener('visibilitychange', this._onVisibility);
    if (this._offTheme) this._offTheme();
    if (this.instance) {
      this.instance.dispose();
      this.instance = null;
    }
    unregisterChart(this);
    if (this.host) this.host.textContent = '';
  }
}

/** Circular gauge (0..100) used for CPU / memory / data-disk utilization. */
export class GaugeChart {
  constructor(host, options = {}) {
    if (!host) throw new Error('GaugeChart: host element is required');
    this.host = host;
    this.options = Object.assign(
      {
        label: '',
        unit: '%',
        min: 0,
        max: 100,
        warnAt: 90,
        dangerAt: 96,
        value: null,
        ariaLabel: '利用率仪表盘',
      },
      options,
    );
    this.value = null;
    this.instance = null;
    this._destroyed = false;
    this._dirty = false;
    this._theme = getTheme();
    this._offTheme = onThemeChange(() => this._recreate());
    this._onVisibility = () => {
      if (!document.hidden && this._dirty) this._apply();
    };
    document.addEventListener('visibilitychange', this._onVisibility);
    this._init();
    const registry = chartRegistry();
    if (registry) registry.charts.push(this);
    if (this.options.value !== null && this.options.value !== undefined) this.setValue(this.options.value);
  }

  _init() {
    this._unavailable = !ensureEcharts(this.host);
    if (this._unavailable) return;
    this.host.classList.add('gauge-canvas');
    this.instance = window.echarts.init(this.host, null, { renderer: 'canvas' });
    this.instance.setOption(this._option());
  }

  _toneColor(value) {
    const colors = palette(this._theme);
    if (value === null || value === undefined) return colors.muted;
    if (value >= this.options.dangerAt) return colors.danger;
    if (value >= this.options.warnAt) return colors.warn;
    return colors.accent;
  }

  _option() {
    const colors = palette(this._theme);
    const self = this;
    const stops = [
      [this.options.warnAt / 100, colors.ok],
      [this.options.dangerAt / 100, colors.warn],
      [1, colors.danger],
    ];
    const current = this.value;
    const color = this._toneColor(current);
    return {
      animation: false,
      backgroundColor: 'transparent',
      series: [
        {
          type: 'gauge',
          startAngle: 220,
          endAngle: -40,
          min: this.options.min,
          max: this.options.max,
          radius: '100%',
          center: ['50%', '60%'],
          progress: { show: true, width: 11, roundCap: true, itemStyle: { color } },
          axisLine: { lineStyle: { width: 11, color: stops } },
          pointer: { show: false },
          axisTick: { show: false },
          splitLine: { show: false },
          axisLabel: { show: false },
          anchor: { show: false },
          title: { show: false },
          detail: {
            valueAnimation: false,
            offsetCenter: [0, '0%'],
            fontSize: 25,
            fontWeight: 650,
            color: colors.text,
            fontFamily: 'inherit',
            formatter: (value) => (self.value === null ? '—' : fmtPctValue(Number(value), 1)),
          },
          data: [{ value: current === null ? 0 : Number(current) }],
        },
      ],
    };
  }

  setValue(value) {
    const numeric = Number(value);
    this.value = Number.isFinite(numeric) ? numeric : null;
    this._dirty = true;
    if (document.hidden) return this;
    this._apply();
    return this;
  }

  _apply() {
    if (this._destroyed || this._unavailable || !this.instance) return;
    const current = this.value;
    this.instance.setOption({
      series: [
        {
          progress: { itemStyle: { color: this._toneColor(current) } },
          detail: {
            formatter: () => (current === null ? '—' : fmtPctValue(current, 1)),
          },
          data: [{ value: current === null ? 0 : current }],
        },
      ],
    });
    this._dirty = false;
  }

  _recreate() {
    if (this._destroyed || this._unavailable) return;
    if (this.instance) {
      this.instance.dispose();
      this.instance = null;
    }
    this._theme = getTheme();
    this._init();
    this._apply();
  }

  destroy() {
    this._destroyed = true;
    document.removeEventListener('visibilitychange', this._onVisibility);
    if (this._offTheme) this._offTheme();
    if (this.instance) {
      this.instance.dispose();
      this.instance = null;
    }
    unregisterChart(this);
    if (this.host) this.host.textContent = '';
  }
}

/** Small helper that owns a page's chart instances. */
export class ChartGroup {
  constructor() {
    this.charts = [];
  }

  add(chart) {
    if (chart) this.charts.push(chart);
    return chart;
  }

  destroy() {
    for (const chart of this.charts) {
      try {
        chart.destroy();
      } catch (error) {
        console.error('chart destroy failed', error);
      }
    }
    this.charts = [];
  }
}

function hexWithAlpha(hex, alpha) {
  const value = String(hex || '').trim();
  if (!/^#[0-9a-fA-F]{6}$/.test(value)) return value;
  const r = parseInt(value.slice(1, 3), 16);
  const g = parseInt(value.slice(3, 5), 16);
  const b = parseInt(value.slice(5, 7), 16);
  return 'rgba(' + r + ', ' + g + ', ' + b + ', ' + alpha + ')';
}

export function chartCount() {
  const registry = chartRegistry();
  return registry ? registry.charts.length : 0;
}
