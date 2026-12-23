import { api, describeError, isAbort, latestRequest } from './api.js';
import { isoDate, stageLabel, stageStatus, pluralize } from './format.js';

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

// The flow is drawn the way job-search Sankey diagrams usually are: the applications move right,
// stage by stage, and what stopped at a stage ends next to it, with its own box and count.
const MARGIN = 8;
const GAP = 18; // pixels between two nodes in a column
const CHART_HEIGHT = 440;
const MAX_UNIT = 70; // the tallest one application is drawn, so a handful do not fill the chart
const MIN_HEIGHT = 140;
const COLUMN_WIDTH = 170; // the narrowest a column gets before the chart scrolls sideways
// The stages applications move through, left to right. Only those in the data get a column.
const STEPS = ['applied', 'assessment', 'interviewing', 'offer'];
// Ends in the order they stack under their column, the ones still open first.
const END_ORDER = ['accepted', 'waiting', 'withdrawn', 'rejected', 'ghosted'];

// Edges from /api/stats/flow -> nodes with a column and a place in it. Heights are counted in
// applications (top, value) plus whole gaps (gaps), and become pixels once the chart size is known.
//
// A stage can be skipped (an interview with no assessment), and those ribbons run along the top.
// So each stage starts below the applications passing over its column, which keeps them from
// crossing, with a gap so that they do not merge with the stage's own ribbons. The exception is an offer straight after an assessment while others went on to
// interviews: its ribbon has to cross one.
export function layoutFlow(edges) {
  const present = STEPS.filter((stage) => edges.some((e) => e.from === stage || e.to === stage));
  const columnOf = (stage) => present.indexOf(stage);
  const isStep = (stage) => STEPS.includes(stage);
  const sum = (list) => list.reduce((total, e) => total + e.count, 0);
  const passingOver = (column) =>
    edges.filter((e) => isStep(e.to) && columnOf(e.from) < column && columnOf(e.to) > column);

  const nodes = [];
  const byKey = new Map();
  const add = (node) => {
    byKey.set(node.key, nodes.length);
    nodes.push(node);
  };

  for (const stage of present) {
    const value = Math.max(sum(edges.filter((e) => e.to === stage)), sum(edges.filter((e) => e.from === stage)));
    const above = passingOver(columnOf(stage));
    const gaps = new Set(above.map((e) => e.to)).size; // one for each later stage they are bound for
    add({ key: stage, stage, from: '', value, column: columnOf(stage), top: sum(above), gaps });
  }

  const ends = edges
    .filter((e) => !isStep(e.to))
    .sort((a, b) => columnOf(a.from) - columnOf(b.from) || END_ORDER.indexOf(a.to) - END_ORDER.indexOf(b.to));
  const columns = new Map(); // column -> where its next end node goes
  for (const edge of ends) {
    const column = columnOf(edge.from) + 1;
    if (!columns.has(column)) {
      // Under the stage in this column, if it has one. The column after the last stage does not.
      const above = nodes.find((node) => node.column === column);
      columns.set(column, above ? { top: above.top + above.value, gaps: above.gaps + 1 } : { top: 0, gaps: 0 });
    }
    const next = columns.get(column);
    add({ key: `${edge.from}>${edge.to}`, stage: edge.to, from: edge.from, value: edge.count, column, top: next.top, gaps: next.gaps });
    next.top += edge.count;
    next.gaps += 1;
  }

  const links = edges.map((e) => ({
    source: byKey.get(e.from),
    target: byKey.get(isStep(e.to) ? e.to : `${e.from}>${e.to}`),
    value: e.count,
    edge: e,
  }));

  return {
    nodes,
    links,
    total: sum(edges.filter((e) => e.from === 'applied')),
    sinks: nodes.filter((_, i) => !links.some((l) => l.source === i)).length,
    lastColumn: Math.max(0, ...nodes.map((node) => node.column)),
    maxGaps: Math.max(0, ...nodes.map((node) => node.gaps)),
  };
}

// The layout -> the Plotly trace, for a plot area plotHeight pixels tall.
export function buildSankey(flow, plotHeight, colorOf) {
  const { nodes, links, total, sinks, lastColumn, maxGaps } = flow;
  // Plotly picks the height of one application itself, assuming every end node is stacked in one
  // column with node.pad between them. This pad makes it pick the height that leaves room for
  // maxGaps gaps, which is what our own placement needs.
  const pad = sinks > 1 ? (maxGaps * GAP) / (sinks - 1) : 0;
  const unit = (plotHeight - maxGaps * GAP) / total;
  const clamp = (v) => Math.min(0.999, Math.max(0.001, v)); // Plotly ignores a position of exactly 0

  const labels = nodes.map((node) => stageLabel(node.stage, node.from, node.value));
  const colors = nodes.map((node) => colorOf(node.stage));

  return {
    type: 'sankey',
    orientation: 'h',
    arrangement: 'fixed',
    node: {
      // The count first and in bold, as these diagrams usually have it.
      label: nodes.map((node, i) => `<b>${node.value}</b> ${labels[i]}`),
      color: colors,
      x: nodes.map((node) => clamp(node.column / lastColumn)),
      y: nodes.map((node) => clamp((node.top * unit + node.gaps * GAP + (node.value * unit) / 2) / plotHeight)),
      thickness: 14,
      pad,
      line: { width: 0 },
      customdata: nodes.map((node, i) => `${labels[i]}<br>${pluralize(node.value, 'application')}`),
      hovertemplate: '%{customdata}<extra></extra>',
    },
    link: {
      source: links.map((l) => l.source),
      target: links.map((l) => l.target),
      value: links.map((l) => l.value),
      color: links.map((l) => withAlpha(colors[l.target], 0.35)),
      customdata: links.map((l) => `${stageLabel(l.edge.from)} → ${stageLabel(l.edge.to, l.edge.from)}<br>${pluralize(l.value, 'application')}`),
      hovertemplate: '%{customdata}<extra></extra>',
    },
  };
}

// The Stats page. status is one of: loading, ready, empty, error.
// chartStatus is one of: pending, drawn, failed (the page stays useful without the chart).
export default () => ({
  status: 'loading',
  chartStatus: 'pending',
  imageFailed: false,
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
      const flow = layoutFlow(this.flow);
      // Shorter for a handful of applications, taller if a column has many ends, and wide enough
      // for the labels: a narrow screen scrolls sideways.
      const gaps = flow.maxGaps * GAP;
      const height = Math.max(MIN_HEIGHT, gaps + 320 > CHART_HEIGHT ? gaps + 320
        : Math.min(CHART_HEIGHT, flow.total * MAX_UNIT + gaps + 2 * MARGIN));
      el.style.height = `${height}px`;
      el.style.minWidth = `${(flow.lastColumn + 1) * COLUMN_WIDTH}px`;
      const trace = buildSankey(flow, height - 2 * MARGIN, colorOf);
      // Labels sit on translucent ribbons, so they get a halo in the page background colour to
      // stay legible whatever is behind them. Only the labels: on the hover box it just blurs.
      trace.textfont = { family: cssVar('--font-sans'), size: 15, color: cssVar('--text'), shadow: halo(cssVar('--bg')) };
      const layout = {
        margin: { l: MARGIN, r: MARGIN, t: MARGIN, b: MARGIN },
        paper_bgcolor: 'rgba(0, 0, 0, 0)',
        plot_bgcolor: 'rgba(0, 0, 0, 0)',
        font: { family: cssVar('--font-sans'), color: cssVar('--text') },
        hoverlabel: {
          bgcolor: cssVar('--surface-bg'),
          bordercolor: cssVar('--border-control'),
          font: { family: cssVar('--font-sans'), size: 14, color: cssVar('--text'), shadow: 'none' },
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

  // The chart as it is on screen, as a PNG twice the size so it stays sharp when shared, with
  // the page's background and a margin around it.
  async saveImage() {
    const el = this.chartEl;
    if (!el) return;
    this.imageFailed = false;
    const edge = 24;
    try {
      const layout = {
        ...el.layout,
        margin: { l: edge, r: edge, t: edge, b: edge },
        paper_bgcolor: cssVar('--bg'),
      };
      const extra = 2 * (edge - MARGIN);
      const url = await window.Plotly.toImage(
        { data: el.data, layout },
        { format: 'png', width: el.clientWidth + extra, height: el.clientHeight + extra, scale: 2 },
      );
      const link = document.createElement('a');
      link.href = url;
      link.download = `job-search-${isoDate()}.png`;
      link.click();
    } catch (err) {
      console.error('Sankey could not be saved', err);
      this.imageFailed = true;
    }
  },

  // Retry button: show the chart area again first, so Plotly never draws into a hidden element.
  async retryChart() {
    this.chartStatus = 'pending';
    await this.$nextTick();
    this.draw();
  },
});
