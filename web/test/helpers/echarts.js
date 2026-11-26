// Minimal ECharts 6 stand-in: records every setOption payload so tests can
// assert the chart layer really receives the expected data/options.

export function installEcharts() {
  const instances = [];

  class FakeLinearGradient {
    constructor(x0, y0, x1, y1, stops) {
      this.kind = 'linear';
      this.coords = [x0, y0, x1, y1];
      this.stops = stops;
    }
  }

  const echarts = {
    init(host, theme, opts) {
      const instance = {
        host,
        theme,
        opts,
        options: [],
        disposed: false,
        resized: 0,
        setOption(option, settings) {
          this.options.push({ option, settings });
        },
        resize() {
          this.resized += 1;
        },
        dispose() {
          this.disposed = true;
        },
      };
      instances.push(instance);
      return instance;
    },
    graphic: { LinearGradient: FakeLinearGradient },
  };

  globalThis.window.echarts = echarts;
  globalThis.echarts = echarts;
  return { echarts, instances };
}

export function removeEcharts() {
  if (globalThis.window) delete globalThis.window.echarts;
  delete globalThis.echarts;
}

/** Latest option object passed to a fake instance. */
export function latestOption(instance) {
  return instance.options.length ? instance.options[instance.options.length - 1].option : null;
}
