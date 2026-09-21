import { api, describeError, isAbort, latestRequest } from './api.js';
import { setPageTitle } from './page.js';

// One application with its event timeline. status is one of: loading, ready, notfound, error.
// confirming is null, 'application', or the id of the event whose delete is being confirmed.
export default (id) => ({
  status: 'loading',
  error: null,
  app: null,
  confirming: null,
  working: false, // a write (add/delete) is in flight
  actionError: null,
  form: { status: 'interviewing', notes: '' },
  formError: null,
  request: latestRequest(),

  init() {
    this.load();
  },

  destroy() {
    this.request.cancel();
  },

  get heading() {
    if (this.status === 'notfound') return 'Application not found';
    return this.app?.company ?? 'Application';
  },

  get events() {
    return this.app?.events ?? [];
  },

  // The server only accepts deleting the newest event, and never the only one.
  get deletableEventId() {
    return this.events.length > 1 ? this.events[this.events.length - 1].id : null;
  },

  // quiet refreshes keep the page on screen (after an add or delete) instead of showing "Loading…".
  async load({ quiet = false } = {}) {
    if (!quiet) {
      this.status = 'loading';
      this.error = null;
    }
    const signal = this.request.next();
    try {
      this.app = await api.getApplication(id, signal);
      this.status = 'ready';
      setPageTitle(`${this.app.company} · ${this.app.role_title}`);
    } catch (err) {
      if (isAbort(err)) return;
      if (err.status === 404) {
        this.status = 'notfound';
        setPageTitle('Application not found');
      } else if (quiet && this.app) {
        // The write succeeded but the refresh failed; keep what is on screen and say so.
        this.actionError = 'Saved, but the page could not refresh. Reload to see the latest.';
      } else {
        this.error = describeError(err);
        this.status = 'error';
      }
    }
  },

  async addEvent() {
    if (this.working) return;
    this.working = true;
    this.formError = null;
    try {
      const notes = this.form.notes.trim();
      await api.createEvent(id, { status: this.form.status, ...(notes && { notes }) });
      this.form.notes = '';
      await this.load({ quiet: true });
    } catch (err) {
      this.formError = describeError(err).message;
    } finally {
      this.working = false;
    }
  },

  async deleteEvent(eventId) {
    if (this.working) return;
    this.working = true;
    this.actionError = null;
    try {
      await api.deleteEvent(id, eventId);
    } catch (err) {
      this.actionError = describeError(err).message;
    }
    this.confirming = null;
    this.working = false;
    // Refresh either way: after a refusal the timeline may not be what was on screen.
    await this.load({ quiet: true });
  },

  async deleteApplication() {
    if (this.working) return;
    this.working = true;
    this.actionError = null;
    try {
      await api.deleteApplication(id);
      location.hash = '#/applications';
    } catch (err) {
      this.actionError = describeError(err).message;
      this.confirming = null;
      this.working = false;
    }
  },

});
