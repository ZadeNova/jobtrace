import { api, describeError, isAbort, latestRequest } from './api.js';
import { isoDate, stageLabel, statusLabel } from './format.js';
import { onReturn, setPageTitle } from './page.js';

// One application with its event timeline. status is one of: loading, ready, notfound, error.
// confirming is null, 'application', or the id of the event whose delete is being confirmed.
// editing is null or the id of the event whose notes and date are being edited.
export default (id) => ({
  status: 'loading',
  error: null,
  app: null,
  confirming: null,
  editing: null,
  editForm: { occurred_at: '', notes: '' },
  editError: null,
  working: false, // a write (add/delete) is in flight
  actionError: null,
  stale: false, // the last refresh after a write failed, so the page may be out of date
  form: { status: '', occurred_at: isoDate(), notes: '' }, // '' until a button is chosen
  today: isoDate(), // the newest date the API accepts, so the date input's max
  dateChosen: false, // the user picked the date, so a new day must not change it
  stopWatching: null,
  formError: null,
  request: latestRequest(),

  init() {
    this.load();
    this.stopWatching = onReturn(() => this.refreshToday());
  },

  destroy() {
    this.request.cancel();
    this.stopWatching?.();
  },

  // A page left open past midnight would otherwise still offer yesterday, as both the default
  // date and the latest one allowed.
  refreshToday() {
    this.today = isoDate();
    if (!this.dateChosen) this.form.occurred_at = this.today;
  },

  get heading() {
    if (this.status === 'notfound') return 'Application not found';
    return this.app?.company ?? 'Application';
  },

  get events() {
    return this.app?.events ?? [];
  },

  // The date of the newest update, the earliest the next one may have (the server refuses a
  // date before it; the input's min only saves a round trip).
  get latestEventDate() {
    const latest = this.events[this.events.length - 1];
    return latest ? latest.occurred_at.slice(0, 10) : '';
  },

  // What may follow the current status. The server decides; empty means the application has ended.
  get nextStatuses() {
    return this.app?.next_statuses ?? [];
  },

  // A button says what happened. After an offer the words are the chart's.
  choiceLabel(status) {
    const current = this.app?.current_status;
    if (current === 'offer') return stageLabel(status, 'offer');
    if (status === 'interviewing' && current === 'interviewing') return 'Got another interview';
    const said = { assessment: 'Got an assessment', interviewing: 'Got an interview', offer: 'Got an offer', withdrawn: 'I withdrew' };
    return said[status] ?? statusLabel(status);
  },

  // The "applied" event belongs to the application, and is changed with its Edit button.
  canEdit(event) {
    return event.status !== 'applied';
  },

  // The dates an update can move between: those of its neighbours, and today after the latest.
  editLimits(eventId) {
    const i = this.events.findIndex((event) => event.id === eventId);
    const day = (event) => event?.occurred_at.slice(0, 10);
    return { min: day(this.events[i - 1]) ?? '', max: day(this.events[i + 1]) ?? this.today };
  },

  startEdit(event) {
    this.confirming = null;
    this.editError = null;
    this.editForm = { occurred_at: event.occurred_at.slice(0, 10), notes: event.notes ?? '' };
    this.editing = event.id;
    this.focusLater(`#edit-date-${event.id}`);
  },

  cancelEdit() {
    if (this.working) return; // Escape during a save would hide a refusal and lose the text
    const eventId = this.editing;
    this.editing = null;
    this.focusLater(`#edit-event-${eventId}`);
  },

  async saveEdit(eventId) {
    if (this.working) return;
    this.working = true;
    this.editError = null;
    this.actionError = null;
    try {
      await api.updateEvent(id, eventId, {
        occurred_at: this.editForm.occurred_at,
        notes: this.editForm.notes.trim(),
      });
      this.editing = null;
      await this.load({ quiet: true });
      this.focusLater(`#edit-event-${eventId}`);
    } catch (err) {
      if (err.status === 404) {
        // Removed somewhere else, so there is nothing to save to: show what is there now.
        this.editing = null;
        this.actionError = describeError(err).message;
        await this.load({ quiet: true });
        this.focusLater('#detail-timeline');
      } else {
        this.editError = describeError(err).message; // the form stays, with what was typed
      }
    } finally {
      this.working = false;
    }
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
      if (!this.nextStatuses.includes(this.form.status)) this.form.status = '';
      this.status = 'ready';
      this.stale = false;
      setPageTitle(`${this.app.company} · ${this.app.role_title}`);
    } catch (err) {
      if (isAbort(err)) return;
      if (err.status === 404) {
        this.status = 'notfound';
        setPageTitle('Application not found');
      } else if (quiet && this.app) {
        // A refresh after a write failed; keep what is on screen and say so.
        this.stale = true;
      } else {
        this.error = describeError(err);
        this.status = 'error';
      }
    }
  },

  // The confirmation swaps one set of buttons for another, which removes the button that had
  // keyboard focus and drops focus back to the top of the page. These put it somewhere sensible:
  // on the safe choice (Cancel) when asking, back on the Delete button when cancelling, and on
  // the Timeline heading after an event has gone.
  focusLater(...selectors) {
    this.$nextTick(() => {
      for (const selector of selectors) {
        const el = document.querySelector(selector);
        if (el) {
          el.focus();
          return;
        }
      }
    });
  },

  askDelete(target) {
    this.confirming = target;
    this.focusLater(target === 'application' ? '#cancel-delete-application' : '#cancel-delete-event');
  },

  cancelDelete() {
    const target = this.confirming;
    this.confirming = null;
    this.focusLater(target === 'application' ? '#delete-application' : '#delete-event');
  },

  async addEvent() {
    if (this.working || !this.form.status) return;
    this.working = true;
    this.formError = null;
    this.actionError = null;
    try {
      const notes = this.form.notes.trim();
      await api.createEvent(id, {
        status: this.form.status,
        ...(this.form.occurred_at && { occurred_at: this.form.occurred_at }),
        ...(notes && { notes }),
      });
      // Nothing chosen again, so a second click cannot add the same update.
      this.form.status = '';
      this.form.notes = '';
      this.dateChosen = false;
      this.refreshToday();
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
    let refused = false;
    try {
      await api.deleteEvent(id, eventId);
    } catch (err) {
      this.actionError = describeError(err).message;
      refused = true;
    }
    this.confirming = null;
    this.working = false;
    this.form.status = '';
    this.formError = null;
    // Refresh either way: after a refusal the timeline may not be what was on screen.
    await this.load({ quiet: true });
    // The deleted event's button is gone; after a refusal the Delete button is still there.
    this.focusLater(...(refused ? ['#delete-event', '#detail-timeline'] : ['#detail-timeline']));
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
      this.focusLater('#delete-application');
    }
  },

});
