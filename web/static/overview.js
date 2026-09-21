import { api, describeError, isAbort, latestRequest } from './api.js';

// The landing page: figures, current status counts and the newest applications.
// status is one of: loading, ready, empty, error.
export default () => ({
  status: 'loading',
  error: null,
  summary: null,
  breakdown: [],
  recent: [],
  request: latestRequest(),

  init() {
    this.load();
  },

  destroy() {
    this.request.cancel();
  },

  async load() {
    this.status = 'loading';
    this.error = null;
    const signal = this.request.next();
    try {
      const [summary, breakdown, list] = await Promise.all([
        api.summary(signal),
        api.statusBreakdown(signal),
        api.listApplications({ page: 1, page_size: 5 }, signal),
      ]);
      this.summary = summary;
      this.breakdown = breakdown;
      this.recent = list.items;
      this.status = summary.total_applications === 0 ? 'empty' : 'ready';
    } catch (err) {
      if (isAbort(err)) return;
      this.error = describeError(err);
      this.status = 'error';
    }
  },
});
