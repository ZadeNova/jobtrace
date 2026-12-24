import { api, describeError, isAbort, latestRequest } from './api.js';
import { isoDate } from './format.js';
import { onReturn, setPageTitle } from './page.js';

// The add and edit form. id is null when adding. status is one of: loading, ready, notfound, error.
// Required-field checks here only save a round trip; the server validates again and its
// message is shown if it still refuses.
export default (id) => ({
  editing: id != null,
  status: id == null ? 'ready' : 'loading',
  error: null,
  fields: { company: '', role_title: '', applied_at: isoDate(), notes: '' },
  today: isoDate(), // the newest date the API accepts, so the date input's max
  dateChosen: false, // the user picked the date, so a new day must not change it
  stopWatching: null,
  loadedAppliedAt: null, // what the server had, so an edit only sends the date if it changed
  errors: { company: '', role_title: '', applied_at: '' },
  submitting: false,
  submitError: null,
  request: latestRequest(),

  init() {
    if (this.editing) this.load();
    this.stopWatching = onReturn(() => this.refreshToday());
  },

  destroy() {
    this.request.cancel();
    this.stopWatching?.();
  },

  // A page left open past midnight would otherwise still offer yesterday. When editing, the date
  // is the stored one, so only the latest date allowed moves.
  refreshToday() {
    this.today = isoDate();
    if (!this.editing && !this.dateChosen) this.fields.applied_at = this.today;
  },

  get heading() {
    if (this.status === 'notfound') return 'Application not found';
    return this.editing ? 'Edit application' : 'Add application';
  },

  get cancelHref() {
    return this.editing ? `#/applications/${id}` : '#/applications';
  },

  async load() {
    this.status = 'loading';
    this.error = null;
    const signal = this.request.next();
    try {
      const app = await api.getApplication(id, signal);
      // applied_at arrives as midnight UTC of the day, so its first ten characters are the day.
      this.loadedAppliedAt = app.applied_at.slice(0, 10);
      this.fields = {
        company: app.company,
        role_title: app.role_title,
        applied_at: this.loadedAppliedAt,
        notes: app.notes ?? '',
      };
      this.status = 'ready';
    } catch (err) {
      if (isAbort(err)) return;
      if (err.status === 404) {
        this.status = 'notfound';
        setPageTitle('Application not found');
      } else {
        this.error = describeError(err);
        this.status = 'error';
      }
    }
  },

  validate() {
    this.errors.company = this.fields.company.trim() ? '' : 'Enter the company.';
    this.errors.role_title = this.fields.role_title.trim() ? '' : 'Enter the role.';
    this.errors.applied_at = this.fields.applied_at ? '' : 'Enter the date you applied.';
    return !Object.values(this.errors).some(Boolean);
  },

  async submit() {
    if (this.submitting) return;
    this.submitError = null;
    if (!this.validate()) {
      const first = Object.keys(this.errors).find((field) => this.errors[field]);
      document.getElementById(`field-${first}`)?.focus();
      return;
    }

    const company = this.fields.company.trim();
    const role_title = this.fields.role_title.trim();
    const notes = this.fields.notes.trim();
    const applied_at = this.fields.applied_at;

    this.submitting = true;
    try {
      if (this.editing) {
        // The API cannot set notes back to null, so clearing them sends an empty string.
        await api.updateApplication(id, {
          company,
          role_title,
          notes,
          ...(applied_at !== this.loadedAppliedAt && { applied_at }),
        });
        location.hash = `#/applications/${id}`;
      } else {
        const created = await api.createApplication({
          company,
          role_title,
          applied_at,
          ...(notes && { notes }),
        });
        location.hash = `#/applications/${created.id}`;
      }
    } catch (err) {
      this.submitError = describeError(err).message;
      this.submitting = false;
    }
  },
});
