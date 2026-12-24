import { api, describeError, isAbort, latestRequest } from './api.js';
import { STATUSES } from './format.js';

const PAGE_SIZE = 20;
const DATE = /^\d{4}-\d{2}-\d{2}$/;
const NO_FILTERS = { company: '', role: '', status: '', after: '', before: '' };

// URL query -> list state. Anything invalid is ignored rather than trusted.
export function readQuery(query = {}) {
  const page = Number(query.page);
  return {
    page: Number.isInteger(page) && page > 0 ? page : 1,
    filters: {
      company: (query.company ?? '').trim(),
      role: (query.role ?? '').trim(),
      status: STATUSES.includes(query.status) ? query.status : '',
      after: DATE.test(query.after ?? '') ? query.after : '',
      before: DATE.test(query.before ?? '') ? query.before : '',
    },
  };
}

// List state -> hash. Defaults are left out so the plain list has a plain URL.
export function toHash(filters, page) {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(filters)) {
    if (value) params.set(key, value);
  }
  if (page > 1) params.set('page', String(page));
  const text = params.toString();
  return text ? `#/applications?${text}` : '#/applications';
}

// The applications list. status is one of: loading, ready, error.
export default (initialQuery) => {
  const initial = readQuery(initialQuery);
  return {
    status: 'loading',
    busy: false, // a refresh is in flight while the previous results are still shown
    error: null,
    items: [],
    total: 0,
    noneYet: false, // the last answer, with no filters set, was that there are no applications
    page: initial.page,
    pageSize: PAGE_SIZE,
    filters: initial.filters,
    loadedKey: '',
    request: latestRequest(),

    init() {
      this.load();
      // Typing in a filter loads results; the filtersKey check ignores changes we made
      // ourselves (e.g. when the route resets the filters).
      for (const key of Object.keys(NO_FILTERS)) {
        this.$watch(`filters.${key}`, () => this.filtersChanged());
      }
    },

    destroy() {
      this.request.cancel();
    },

    get filtersKey() {
      return JSON.stringify(this.filters);
    },
    get pages() {
      return Math.max(1, Math.ceil(this.total / this.pageSize));
    },
    get hasFilters() {
      return Object.values(this.filters).some(Boolean);
    },
    get rangeInvalid() {
      const { after, before } = this.filters;
      return Boolean(after && before && after > before);
    },
    get isEmpty() {
      return this.status === 'ready' && this.total === 0;
    },

    // The nav link (#/applications) was clicked while already on the list: take the URL's state.
    routeChanged(route) {
      if (route.name !== 'list') return;
      const next = readQuery(route.query);
      this.filters = next.filters;
      this.page = next.page;
      this.load();
    },

    filtersChanged() {
      if (this.filtersKey === this.loadedKey) return;
      this.page = 1;
      this.load();
    },

    goToPage(page) {
      this.page = Math.min(Math.max(1, page), this.pages);
      this.load();
    },

    clearFilters() {
      this.filters = { ...NO_FILTERS };
      this.page = 1;
      this.load();
    },

    async load() {
      this.loadedKey = this.filtersKey;
      history.replaceState(null, '', toHash(this.filters, this.page));
      if (this.status !== 'ready') this.status = 'loading';
      this.busy = true;
      this.error = null;
      const signal = this.request.next();
      const f = this.filters;
      try {
        const result = await api.listApplications(
          { page: this.page, page_size: this.pageSize, company: f.company, role_title: f.role, status: f.status, applied_after: f.after, applied_before: f.before },
          signal,
        );
        // Filters narrowed the list while on a later page: step back to the last real page.
        if (result.items.length === 0 && result.total > 0 && this.page > 1) {
          this.page = Math.ceil(result.total / this.pageSize);
          return this.load();
        }
        this.items = result.items;
        this.total = result.total;
        // Decided here and not from the filters as typed: emptying a box would otherwise look like
        // this for a moment, and remove the filter bar from under the cursor.
        this.noneYet = result.total === 0 && !this.hasFilters;
        this.page = result.page;
        this.status = 'ready';
        this.busy = false;
      } catch (err) {
        if (isAbort(err)) return;
        this.error = describeError(err);
        this.status = 'error';
        this.busy = false;
      }
    },
  };
};
