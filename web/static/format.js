// Display formatting. Everything is a calendar date in Singapore (single-user app, see frontend.md).

const TIME_ZONE = 'Asia/Singapore';
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

const parts = new Intl.DateTimeFormat('en-GB', {
  timeZone: TIME_ZONE,
  year: 'numeric',
  month: 'numeric',
  day: 'numeric',
});

function sgt(value) {
  // new Date(null) is the 1970 epoch, and status_updated_at can be null, so reject it first.
  if (value === null || value === undefined || value === '') return null;
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return null;
  const p = {};
  for (const { type, value: v } of parts.formatToParts(date)) p[type] = v;
  return p;
}

// "18 Sep 2026". applied_at and occurred_at are calendar dates the API sends as midnight UTC,
// which is the same calendar day in Singapore.
export function formatDate(value) {
  const p = sgt(value);
  return p ? `${Number(p.day)} ${MONTHS[Number(p.month) - 1]} ${p.year}` : '';
}

// "2026-09-18", the value a date input holds and the API takes. Today in Singapore by default,
// because that is the day the API counts as today (its limit for the newest date).
export function isoDate(value = new Date()) {
  const p = sgt(value);
  return p ? `${p.year}-${p.month.padStart(2, '0')}-${p.day.padStart(2, '0')}` : '';
}

function dayNumber(p) {
  return Date.UTC(Number(p.year), Number(p.month) - 1, Number(p.day)) / 86400000;
}

// "today", "1d ago", "12d ago", counted in Singapore calendar days.
export function relativeDays(value, now = new Date()) {
  const then = sgt(value);
  if (!then) return '';
  const days = dayNumber(sgt(now)) - dayNumber(then);
  return days <= 0 ? 'today' : `${days}d ago`;
}

export const STATUS_LABELS = {
  applied: 'Applied',
  assessment: 'Assessment',
  interviewing: 'Interviewing',
  offer: 'Offer',
  accepted: 'Accepted',
  rejected: 'Rejected',
  withdrawn: 'Withdrawn',
  ghosted: 'Ghosted',
};

export const STATUSES = Object.keys(STATUS_LABELS);

export function statusLabel(status) {
  return STATUS_LABELS[status] ?? status ?? '';
}

// "Interviewing · R2" when the round is known, otherwise just the label.
export function statusText(status, round) {
  return status === 'interviewing' && round ? `${statusLabel(status)} · R${round}` : statusLabel(status);
}

// Timeline heading for one event: "Interview 2", "Rejected".
export function eventTitle(event) {
  return event.status === 'interviewing' && event.round_number
    ? `Interview ${event.round_number}`
    : statusLabel(event.status);
}

// The boxes of the Sankey that applications move through, singular and plural.
const STEP_NAMES = {
  applied: ['Application', 'Applications'],
  assessment: ['Assessment', 'Assessments'],
  interviewing: ['Interview', 'Interviews'],
  offer: ['Offer', 'Offers'],
};

// Display name of a stage from /api/stats/flow. from is the stage the flow came from, which changes
// what an end is called: waiting after applying is no reply, and withdrawing after an offer is
// declining it. count picks "1 Interview" or "2 Interviews".
export function stageLabel(stage, from = '', count = 2) {
  if (stage in STEP_NAMES) return STEP_NAMES[stage][count === 1 ? 0 : 1];
  if (stage === 'waiting') {
    if (from === 'applied') return 'No reply yet';
    return from === 'offer' ? 'Deciding' : 'Still waiting';
  }
  if (from === 'offer' && stage === 'withdrawn') return 'Declined';
  if (from === 'offer' && stage === 'rejected') return 'Offer pulled';
  return statusLabel(stage);
}

// Which status colour a Sankey stage uses.
export function stageStatus(stage) {
  if (stage === 'waiting') return 'applied';
  if (stage === 'accepted') return 'offer'; // same colour: the label tells them apart
  return stage;
}

// 30.769... -> "30.8%", 25 -> "25%"
export function percent(value) {
  const rounded = Math.round(Number(value) * 10) / 10;
  return `${Number.isInteger(rounded) ? rounded : rounded.toFixed(1)}%`;
}

export function pluralize(count, singular, plural = `${singular}s`) {
  return `${count} ${count === 1 ? singular : plural}`;
}
