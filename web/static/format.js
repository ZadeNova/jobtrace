// Display formatting. Everything is shown in Singapore time (single-user app, see frontend.md).

const TIME_ZONE = 'Asia/Singapore';
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

const parts = new Intl.DateTimeFormat('en-GB', {
  timeZone: TIME_ZONE,
  year: 'numeric',
  month: 'numeric',
  day: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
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

// "18 Sep 2026". applied_at is a calendar date the API sends as midnight UTC, which is the
// same calendar day in Singapore.
export function formatDate(value) {
  const p = sgt(value);
  return p ? `${Number(p.day)} ${MONTHS[Number(p.month) - 1]} ${p.year}` : '';
}

// "18 Sep 2026 · 14:05"
export function formatDateTime(value) {
  const p = sgt(value);
  return p ? `${formatDate(value)} · ${p.hour}:${p.minute}` : '';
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
  interviewing: 'Interviewing',
  offer: 'Offer',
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

// Sankey stage names from /api/stats/flow: interviewing_round_2 -> "Interview 2".
export function stageLabel(stage) {
  const round = /^interviewing_round_(\d+)$/.exec(stage);
  if (round) return `Interview ${round[1]}`;
  if (stage === 'no_update_yet') return 'No update yet';
  return statusLabel(stage);
}

// Which status colour a Sankey stage uses.
export function stageStatus(stage) {
  if (stage.startsWith('interviewing_round_')) return 'interviewing';
  if (stage === 'no_update_yet') return 'applied';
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
