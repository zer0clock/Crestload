// Hand-written SVG line charts. No external chart library, no canvas.
// Geometry helpers are pure so they can be unit-tested with Node.

import { isFiniteNumber } from './format.js';

export const CHART_COLORS = ['#4cc9f0', '#3fd68c', '#f5b84c', '#ff6b6b', '#b892ff', '#7aa2ff'];

const SVG_NS = 'http://www.w3.org/2000/svg';

function svgEl(tag, attrs) {
  const el = document.createElementNS(SVG_NS, tag);
  if (attrs) {
    for (const [key, value] of Object.entries(attrs)) {
      if (value === null || value === undefined) continue;
      el.setAttribute(key, String(value));
    }
  }
  return el;
}

/**
 * Round axis bounds to friendly steps.
 * Returns { min, max, step, ticks: number[] }.
 */
export function niceTicks(min, max, count = 4) {
  if (!isFiniteNumber(min) || !isFiniteNumber(max)) {
    return { min: 0, max: 1, step: 1, ticks: [0, 1] };
  }
  let lo = min;
  let hi = max;
  if (!(hi > lo)) hi = lo + 1;
  const span = hi - lo;
  const rawStep = span / Math.max(1, count);
  const magnitude = Math.pow(10, Math.floor(Math.log10(rawStep)));
  const normalized = rawStep / magnitude;
  let step;
  if (normalized <= 1) step = 1;
  else if (normalized <= 2) step = 2;
  else if (normalized <= 2.5) step = 2.5;
  else if (normalized <= 5) step = 5;
  else step = 10;
  step *= magnitude;
  const niceMin = Math.floor(lo / step) * step;
  const niceMax = Math.ceil(hi / step) * step;
  const total = Math.round((niceMax - niceMin) / step);
  const ticks = [];
  for (let i = 0; i <= total; i += 1) {
    ticks.push(Number((niceMin + step * i).toFixed(10)));
  }
  return { min: niceMin, max: niceMax, step, ticks };
}

/** Build an SVG path from [{x,y}] points; null points break the line. */
export function buildSeriesPath(points) {
  if (!Array.isArray(points) || points.length === 0) return '';
  let path = '';
  let started = false;
  for (const point of points) {
    if (!point || !isFiniteNumber(point.x) || !isFiniteNumber(point.y)) {
      started = false;
      continue;
    }
    path += (started ? ' L ' : 'M ') + point.x.toFixed(2) + ' ' + point.y.toFixed(2);
    started = true;
  }
  return path;
}

/** Build a filled area path down to a baseline y coordinate. */
export function buildAreaPath(points, baselineY) {
  const usable = (Array.isArray(points) ? points : []).filter(
    (point) => point && isFiniteNumber(point.x) && isFiniteNumber(point.y),
  );
  if (usable.length === 0) return '';
  const line = buildSeriesPath(usable);
  if (!line) return '';
  const first = usable[0];
  const last = usable[usable.length - 1];
  return line + ' L ' + last.x.toFixed(2) + ' ' + baselineY.toFixed(2) + ' L ' + first.x.toFixed(2) + ' ' + baselineY.toFixed(2) + ' Z';
}

/**
 * Pure geometry computation for a multi-series line chart.
 * rows: [{ t, values: { seriesKey: number } }]
 * series: [{ key, label, color }]
 */
export function computeChartGeometry(config = {}) {
  const rows = Array.isArray(config.rows) ? config.rows.filter((row) => row && isFiniteNumber(row.t)) : [];
  const series = Array.isArray(config.series) ? config.series : [];
  const width = isFiniteNumber(config.width) ? config.width : 600;
  const height = isFiniteNumber(config.height) ? config.height : 180;
  const margin = Object.assign({ top: 12, right: 14, bottom: 24, left: 48 }, config.margin || {});
  const yTickCount = config.yTickCount || 4;
  const xTickCount = Math.max(2, config.xTickCount || 5);
  const yFormat = typeof config.yFormat === 'function' ? config.yFormat : (v) => String(v);
  const xFormat = typeof config.xFormat === 'function' ? config.xFormat : (t) => String(t);

  const validRows = rows.slice().sort((a, b) => a.t - b.t);
  if (validRows.length === 0 || series.length === 0) return null;

  const values = [];
  for (const row of validRows) {
    const bucket = row.values || {};
    for (const s of series) {
      const value = bucket[s.key];
      if (isFiniteNumber(value)) values.push(value);
    }
  }
  if (values.length === 0) return null;

  let dataMin = Math.min.apply(null, values);
  let dataMax = Math.max.apply(null, values);
  dataMin = isFiniteNumber(config.yMin) ? config.yMin : Math.min(0, dataMin);
  if (isFiniteNumber(config.yMax)) dataMax = config.yMax;
  if (!(dataMax > dataMin)) dataMax = dataMin + 1;

  const nice = niceTicks(dataMin, dataMax, yTickCount);
  const plotWidth = Math.max(10, width - margin.left - margin.right);
  const plotHeight = Math.max(10, height - margin.top - margin.bottom);
  const xMin = validRows[0].t;
  const xMaxRaw = validRows[validRows.length - 1].t;
  const xMax = xMaxRaw > xMin ? xMaxRaw : xMin + 1;

  const xScale = (t) => margin.left + ((t - xMin) / (xMax - xMin)) * plotWidth;
  const yScale = (v) => margin.top + plotHeight - ((v - nice.min) / (nice.max - nice.min)) * plotHeight;

  const yTicks = nice.ticks.map((value) => ({ value, y: yScale(value), label: yFormat(value) }));
  const xTicks = [];
  for (let i = 0; i < xTickCount; i += 1) {
    const t = xMin + ((xMax - xMin) * i) / (xTickCount - 1);
    xTicks.push({ t, x: xScale(t), label: xFormat(t) });
  }

  const seriesOut = series.map((s) => {
    const points = validRows
      .map((row) => {
        const value = row.values ? row.values[s.key] : undefined;
        if (!isFiniteNumber(value)) return null;
        return { t: row.t, x: xScale(row.t), y: yScale(value), value };
      })
      .filter(Boolean);
    return {
      key: s.key,
      label: s.label,
      color: s.color,
      points,
      path: buildSeriesPath(points),
      areaPath: buildAreaPath(points, yScale(nice.min)),
    };
  });

  return {
    width,
    height,
    margin,
    plot: { x: margin.left, y: margin.top, w: plotWidth, h: plotHeight },
    yTicks,
    xTicks,
    series: seriesOut,
    rows: validRows,
    xMin,
    xMax,
    yMin: nice.min,
    yMax: nice.max,
    xScale,
    yScale,
  };
}

/** Incremental SVG line chart bound to a container element. */
export class LineChart {
  constructor(container, options = {}) {
    this.container = container;
    this.options = Object.assign(
      {
        height: 180,
        series: [],
        yFormat: (value) => String(value),
        xFormat: (t) => String(t),
        yTickCount: 4,
        xTickCount: 5,
        yMin: undefined,
        yMax: undefined,
        area: false,
        emptyText: '暂无数据',
        title: '',
      },
      options,
    );
    this.rows = [];
    this.geometry = null;
    this._destroyed = false;
    this._raf = 0;
    this._tooltipRowIndex = -1;
    this._build();
  }

  _build() {
    this.container.classList.add('chart');
    this.container.textContent = '';
    this._legend = document.createElement('div');
    this._legend.className = 'chart-legend';
    this._canvas = document.createElement('div');
    this._canvas.className = 'chart-canvas';
    this._tooltip = document.createElement('div');
    this._tooltip.className = 'chart-tooltip';
    this._tooltip.hidden = true;
    this._canvas.append(this._tooltip);
    this.container.append(this._legend, this._canvas);
    this._renderLegend();

    this._onPointerMove = (event) => this._handlePointerMove(event);
    this._onPointerLeave = () => this._handlePointerLeave();
    this._canvas.addEventListener('pointermove', this._onPointerMove);
    this._canvas.addEventListener('pointerleave', this._onPointerLeave);

    if (typeof ResizeObserver === 'function') {
      this._resizeObserver = new ResizeObserver(() => this._scheduleDraw());
      this._resizeObserver.observe(this._canvas);
    } else {
      this._onWindowResize = () => this._scheduleDraw();
      window.addEventListener('resize', this._onWindowResize);
    }
  }

  _renderLegend() {
    if (!this._legend) return;
    this._legend.textContent = '';
    for (const s of this.options.series) {
      const item = document.createElement('span');
      item.className = 'chart-legend-item';
      const dot = document.createElement('span');
      dot.className = 'chart-legend-dot';
      dot.style.background = s.color || CHART_COLORS[0];
      const label = document.createElement('span');
      label.textContent = s.label || s.key;
      item.append(dot, label);
      this._legend.append(item);
    }
    this._legend.hidden = this.options.series.length === 0;
  }

  setSeries(series) {
    this.options.series = Array.isArray(series) ? series : [];
    this._renderLegend();
    this._scheduleDraw();
    return this;
  }

  setData(rows) {
    this.rows = Array.isArray(rows) ? rows : [];
    this._scheduleDraw();
    return this;
  }

  _scheduleDraw() {
    if (this._destroyed) return;
    if (this._raf) cancelAnimationFrame(this._raf);
    this._raf = requestAnimationFrame(() => {
      this._raf = 0;
      this._draw();
    });
  }

  _ensureEmpty() {
    if (!this._empty) {
      this._empty = document.createElement('div');
      this._empty.className = 'chart-empty';
      this._empty.textContent = this.options.emptyText;
      this._canvas.append(this._empty);
    }
    return this._empty;
  }

  _draw() {
    if (this._destroyed || !this._canvas) return;
    const width = Math.max(160, Math.floor(this._canvas.clientWidth || this.container.clientWidth || 320));
    const height = this.options.height;
    const geometry = computeChartGeometry({
      rows: this.rows,
      series: this.options.series,
      width,
      height,
      yFormat: this.options.yFormat,
      xFormat: this.options.xFormat,
      yTickCount: this.options.yTickCount,
      xTickCount: this.options.xTickCount,
      yMin: this.options.yMin,
      yMax: this.options.yMax,
    });
    this.geometry = geometry;
    if (!geometry) {
      if (this._svg) this._svg.style.display = 'none';
      this._ensureEmpty().hidden = false;
      this._hideTooltip();
      return;
    }
    if (this._empty) this._empty.hidden = true;

    const svg = svgEl('svg', {
      width,
      height,
      viewBox: '0 0 ' + width + ' ' + height,
      role: 'img',
      'aria-label': this.options.title || '趋势图',
      class: 'chart-svg',
    });

    for (const tick of geometry.yTicks) {
      svg.append(
        svgEl('line', {
          x1: geometry.plot.x,
          y1: tick.y,
          x2: geometry.plot.x + geometry.plot.w,
          y2: tick.y,
          class: 'chart-grid-line',
        }),
      );
      const label = svgEl('text', {
        x: geometry.plot.x - 8,
        y: tick.y + 3.5,
        'text-anchor': 'end',
        class: 'chart-axis-label',
      });
      label.textContent = tick.label;
      svg.append(label);
    }

    svg.append(
      svgEl('line', {
        x1: geometry.plot.x,
        y1: geometry.plot.y + geometry.plot.h,
        x2: geometry.plot.x + geometry.plot.w,
        y2: geometry.plot.y + geometry.plot.h,
        class: 'chart-axis-line',
      }),
    );

    for (const tick of geometry.xTicks) {
      const label = svgEl('text', {
        x: tick.x,
        y: geometry.height - 6,
        'text-anchor': 'middle',
        class: 'chart-axis-label',
      });
      label.textContent = tick.label;
      svg.append(label);
    }

    for (const s of geometry.series) {
      if (this.options.area && s.areaPath) {
        svg.append(
          svgEl('path', {
            d: s.areaPath,
            fill: s.color,
            'fill-opacity': '0.10',
            stroke: 'none',
          }),
        );
      }
      if (s.path) {
        svg.append(
          svgEl('path', {
            d: s.path,
            fill: 'none',
            stroke: s.color,
            'stroke-width': '1.8',
            'stroke-linejoin': 'round',
            'stroke-linecap': 'round',
            class: 'chart-line',
          }),
        );
      }
    }

    this._hoverLine = svgEl('line', {
      x1: 0,
      y1: geometry.plot.y,
      x2: 0,
      y2: geometry.plot.y + geometry.plot.h,
      class: 'chart-hover-line',
      visibility: 'hidden',
    });
    svg.append(this._hoverLine);
    this._hoverDots = geometry.series.map((s) => {
      const dot = svgEl('circle', {
        r: 3,
        fill: s.color,
        stroke: '#0b0f16',
        'stroke-width': 1.5,
        visibility: 'hidden',
      });
      svg.append(dot);
      return dot;
    });

    if (this._svg) this._svg.remove();
    this._svg = svg;
    this._canvas.insertBefore(svg, this._tooltip);
    this._buildPointIndex(geometry);
  }

  _buildPointIndex(geometry) {
    this._pointIndex = geometry.series.map((s) => {
      const map = new Map();
      for (const point of s.points) map.set(point.t, point);
      return map;
    });
    this._xPositions = geometry.rows.map((row) => geometry.xScale(row.t));
  }

  _nearestRowIndex(px) {
    if (!this._xPositions || this._xPositions.length === 0) return -1;
    let best = 0;
    let bestDistance = Infinity;
    for (let i = 0; i < this._xPositions.length; i += 1) {
      const distance = Math.abs(this._xPositions[i] - px);
      if (distance < bestDistance) {
        bestDistance = distance;
        best = i;
      }
    }
    return best;
  }

  _handlePointerMove(event) {
    if (!this.geometry || !this._hoverLine || this._destroyed) return;
    const rect = this._canvas.getBoundingClientRect();
    const px = event.clientX - rect.left;
    if (px < this.geometry.plot.x || px > this.geometry.plot.x + this.geometry.plot.w) {
      this._handlePointerLeave();
      return;
    }
    const index = this._nearestRowIndex(px);
    if (index < 0) return;
    const row = this.geometry.rows[index];
    const x = this._xPositions[index];
    this._hoverLine.setAttribute('x1', x);
    this._hoverLine.setAttribute('x2', x);
    this._hoverLine.setAttribute('visibility', 'visible');

    const lines = [];
    const timeLabel = this.options.xFormat(row.t);
    for (let i = 0; i < this.geometry.series.length; i += 1) {
      const point = this._pointIndex[i].get(row.t);
      const dot = this._hoverDots[i];
      if (point && dot) {
        dot.setAttribute('cx', point.x);
        dot.setAttribute('cy', point.y);
        dot.setAttribute('visibility', 'visible');
        lines.push({
          color: this.geometry.series[i].color,
          label: this.geometry.series[i].label,
          value: this.options.yFormat(point.value),
        });
      } else if (dot) {
        dot.setAttribute('visibility', 'hidden');
      }
    }

    this._tooltip.textContent = '';
    const title = document.createElement('div');
    title.className = 'chart-tooltip-title';
    title.textContent = timeLabel;
    this._tooltip.append(title);
    for (const line of lines) {
      const item = document.createElement('div');
      item.className = 'chart-tooltip-row';
      const dot = document.createElement('span');
      dot.className = 'chart-legend-dot';
      dot.style.background = line.color;
      const label = document.createElement('span');
      label.className = 'chart-tooltip-label';
      label.textContent = line.label;
      const value = document.createElement('span');
      value.className = 'chart-tooltip-value';
      value.textContent = line.value;
      item.append(dot, label, value);
      this._tooltip.append(item);
    }
    this._tooltip.hidden = false;
    const tooltipWidth = Math.min(220, Math.max(120, this._tooltip.offsetWidth || 150));
    let left = x + 12;
    if (left + tooltipWidth > rect.width - 4) left = Math.max(4, x - tooltipWidth - 12);
    this._tooltip.style.left = Math.round(left) + 'px';
    this._tooltip.style.top = '8px';
  }

  _handlePointerLeave() {
    this._hideTooltip();
  }

  _hideTooltip() {
    if (this._tooltip) this._tooltip.hidden = true;
    if (this._hoverLine) this._hoverLine.setAttribute('visibility', 'hidden');
    if (this._hoverDots) {
      for (const dot of this._hoverDots) dot.setAttribute('visibility', 'hidden');
    }
  }

  destroy() {
    this._destroyed = true;
    if (this._raf) cancelAnimationFrame(this._raf);
    if (this._resizeObserver) this._resizeObserver.disconnect();
    if (this._onWindowResize) window.removeEventListener('resize', this._onWindowResize);
    if (this._canvas) {
      this._canvas.removeEventListener('pointermove', this._onPointerMove);
      this._canvas.removeEventListener('pointerleave', this._onPointerLeave);
    }
    this.container.textContent = '';
    this.container.classList.remove('chart');
  }
}

export function createChart(container, options) {
  return new LineChart(container, options);
}
