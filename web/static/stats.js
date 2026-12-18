import { api, describeError, isAbort, latestRequest } from './api.js';
import { stageLabel, stageStatus, pluralize } from './format.js';

// Plotly is 4.5 MB, so it is fetched from the CDN only when the Stats page first needs it.
// Version and hash are pinned (see frontend.md).
const PLOTLY_URL = 'https://cdnjs.cloudflare.com/ajax/libs/plotly.js/2.35.0/plotly.min.js';
const PLOTLY_SRI = 'sha384-TAqBiqItCr14J//ULLD26bSQ8Z6uPnlisSwkvWaqP8SCSiDkgR8jNknuAv8uxSOT';

let plotlyPromise = null;
function loadPlotly() {
  if (window.Plotly) return Promise.resolve(window.Plotly);
  plotlyPromise ??= new Promise((resolve, reject) => {
    const script = document.createElement('script');
    script.src = PLOTLY_URL;
    script.integrity = PLOTLY_SRI;
    script.crossOrigin = 'anonymous';
    script.onload = () => resolve(window.Plotly);
    script.onerror = () => {
      script.remove();
      plotlyPromise = null; // let the next visit try again
      reject(new Error('Plotly failed to load'));
    };
    document.head.append(script);
  });
  return plotlyPromise;
}

// Plotly cannot read CSS variables, so resolve the tokens it needs at draw time.
function cssVar(name) {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

// A text-shadow that reads as an outline: the same colour stacked a few times.
function halo(color) {
  return [0, 1, 2].map(() => `0 0 3px ${color}`).join(', ');
}

function withAlpha(color, alpha) {
  const hex = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(color);
  if (hex) return `rgba(${parseInt(hex[1], 16)}, ${parseInt(hex[2], 16)}, ${parseInt(hex[3], 16)}, ${alpha})`;
  return color;
}

// Edges from /api/stats/flow -> the Plotly Sankey trace. Nodes appear in the order the
// edges first mention them; the counts shown on hover come from the edges, not from Plotly.
export function buildSankey(edges, colorOf) {
  const index = new Map();
  const nodeOf = (stage) => {
    if (!index.has(stage)) index.set(stage, index.size);
    return index.get(stage);
  };
  const source = [];
  const target = [];
  const value = [];
  for (const edge of edges) {
    source.push(nodeOf(edge.from));
    target.push(nodeOf(edge.to));
    value.push(edge.count);
  }

  const stages = [...index.keys()];
  const nodeTotals = stages.map((stage) => {
    const into = edges.filter((e) => e.to === stage).reduce((sum, e) => sum + e.count, 0);
    const out = edges.filter((e) => e.from === stage).reduce((sum, e) => sum + e.count, 0);
    return Math.max(into, out);
  });
  const nodeColors = stages.map((stage) => colorOf(stage));

  return {
    stages,
    trace: {
      type: 'sankey',
      orientation: 'h',
      arrangement: 'snap',
      node: {
        label: stages.map(stageLabel),
        color: nodeColors,
        thickness: 14,
        pad: 16,
        line: { width: 0 },
        customdata: stages.map((stage, i) => `${stageLabel(stage)}<br>${pluralize(nodeTotals[i], 'application')}`),
        hovertemplate: '%{customdata}<extra></extra>',
      },
      link: {
        source,
        target,
        value,
        color: target.map((t) => withAlpha(nodeColors[t], 0.35)),
        customdata: edges.map((e) => `${stageLabel(e.from)} → ${stageLabel(e.to)}<br>${pluralize(e.count, 'application')}`),
        hovertemplate: '%{customdata}<extra></extra>',
      },
    },
  };
}

// The Stats page. status is one of: loading, ready, empty, error.
// chartStatus is one of: pending, drawn, failed (the page stays useful without the chart).
export default () => ({
  status: 'loading',
  chartStatus: 'pending',
  error: null,
  summary: null,
  breakdown: [],
  flow: [],
  request: latestRequest(),
  redraw: null,
  darkQuery: null,
  chartEl: null, // the drawn element, kept so destroy() can purge it once $refs is gone

  init() {
    this.redraw = () => this.draw();
    // The chart's colours are resolved once per draw, so redraw when the theme changes.
    // matchMedia() returns a new object on every call, so keep this one to remove from.
    this.darkQuery = window.matchMedia('(prefers-color-scheme: dark)');
    window.addEventListener('themechange', this.redraw);
    this.darkQuery.addEventListener('change', this.redraw);
    this.load();
  },

  destroy() {
    this.request.cancel();
    window.removeEventListener('themechange', this.redraw);
    this.darkQuery.removeEventListener('change', this.redraw);
    if (window.Plotly && this.chartEl) window.Plotly.purge(this.chartEl);
    this.chartEl = null;
  },

  get maxCount() {
    return Math.max(1, ...this.breakdown.map((row) => row.count));
  },

  async load() {
    this.status = 'loading';
    this.error = null;
    const signal = this.request.next();
    try {
      const [summary, breakdown, flow] = await Promise.all([
        api.summary(signal),
        api.statusBreakdown(signal),
        api.flow(signal),
      ]);
      this.summary = summary;
      this.breakdown = breakdown;
      this.flow = flow;
      this.status = summary.total_applications === 0 ? 'empty' : 'ready';
    } catch (err) {
      if (isAbort(err)) return;
      this.error = describeError(err);
      this.status = 'error';
      return;
    }
    if (this.status === 'ready') {
      await this.$nextTick(); // the chart container is created by the x-if above
      this.draw();
    }
  },

  async draw() {
    const el = this.$refs.sankey;
    if (this.status !== 'ready' || !el || this.flow.length === 0) return;
    let Plotly;
    try {
      Plotly = await loadPlotly();
    } catch {
      this.chartStatus = 'failed';
      return;
    }
    // The user may have left the page or hit Retry while the script was downloading.
    if (!el.isConnected) return;

    try {
      const colorOf = (stage) => cssVar(`--status-${stageStatus(stage)}`);
      const { trace } = buildSankey(this.flow, colorOf);
      const layout = {
        margin: { l: 8, r: 8, t: 8, b: 8 },
        paper_bgcolor: 'rgba(0, 0, 0, 0)',
        plot_bgcolor: 'rgba(0, 0, 0, 0)',
        // Labels sit on translucent ribbons, so they get a halo in the page background colour
        // to stay legible whatever is behind them.
        font: {
          family: cssVar('--font-sans'),
          size: 15,
          weight: 500,
          color: cssVar('--text'),
          shadow: halo(cssVar('--bg')),
        },
      };
      await Plotly.react(el, [trace], layout, { responsive: true, displaylogo: false, displayModeBar: false });
    } catch (err) {
      // Plotly loaded but could not draw this data. Without this the page would say
      // "Loading the chart…" forever. The flow table below the chart still works.
      console.error('Sankey could not be drawn', err);
      try {
        Plotly.purge(el); // drop whatever half-drawn state the failure left behind
      } catch {
        // Nothing useful to do if even the clean-up fails.
      }
      this.chartStatus = 'failed';
      return;
    }
    this.chartEl = el;
    this.chartStatus = 'drawn';
  },

  // Retry button: show the chart area again first, so Plotly never draws into a hidden element.
  async retryChart() {
    this.chartStatus = 'pending';
    await this.$nextTick();
    this.draw();
  },
});
