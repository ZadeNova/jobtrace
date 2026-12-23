// Thin wrapper over the JSON API. The server is the source of truth: this file only sends
// requests and turns failures into one predictable error type.

export class ApiError extends Error {
  constructor(status, message, requestId = null) {
    super(message);
    this.name = 'ApiError';
    this.status = status; // 0 means the server could not be reached
    this.requestId = requestId; // from the X-Request-Id header, for finding the server log line
  }
}

export function isAbort(err) {
  return err instanceof DOMException && err.name === 'AbortError';
}

// What to show the user for a failed request.
export function describeError(err) {
  if (!(err instanceof ApiError)) return { message: 'Something went wrong.', requestId: null };
  if (err.status === 0) return { message: 'Couldn’t reach the server.', requestId: null };
  if (err.status >= 500) return { message: 'The server had a problem.', requestId: err.requestId };
  return { message: err.message, requestId: err.requestId };
}

// Views call next() before each request: it cancels the previous one, so a slow earlier
// response can never overwrite a newer one. cancel() is for when the view goes away.
export function latestRequest() {
  let controller = null;
  return {
    next() {
      controller?.abort();
      controller = new AbortController();
      return controller.signal;
    },
    cancel() {
      controller?.abort();
      controller = null;
    },
  };
}

function withQuery(path, query) {
  if (!query) return path;
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined && value !== null && value !== '') params.set(key, value);
  }
  const text = params.toString();
  return text ? `${path}?${text}` : path;
}

// A request that has not finished by now is treated as unreachable, so a dropped network
// cannot leave a button on "Saving…" forever. Matches the server's WriteTimeout.
const TIMEOUT_MS = 15000;

async function request(method, path, { query, body, signal } = {}) {
  const timeout = AbortSignal.timeout(TIMEOUT_MS);
  const options = { method, signal: signal ? AbortSignal.any([signal, timeout]) : timeout, headers: {} };
  if (body !== undefined) {
    options.headers['Content-Type'] = 'application/json';
    options.body = JSON.stringify(body);
  }

  let response;
  try {
    response = await fetch(`/api${withQuery(path, query)}`, options);
  } catch (err) {
    if (isAbort(err)) throw err;
    throw new ApiError(0, 'Couldn’t reach the server.');
  }

  const requestId = response.headers.get('X-Request-Id');
  if (response.status === 204) return null;

  let data = null;
  try {
    data = await response.json();
  } catch {
    // Non-JSON body: fall through to the status text below.
  }

  if (!response.ok) {
    throw new ApiError(response.status, data?.error || response.statusText || 'Request failed', requestId);
  }
  return data;
}

export const api = {
  listApplications: (query, signal) => request('GET', '/job-applications', { query, signal }),
  getApplication: (id, signal) => request('GET', `/job-applications/${id}`, { signal }),
  createApplication: (body) => request('POST', '/job-applications', { body }),
  updateApplication: (id, body) => request('PATCH', `/job-applications/${id}`, { body }),
  deleteApplication: (id) => request('DELETE', `/job-applications/${id}`),
  createEvent: (id, body) => request('POST', `/job-applications/${id}/events`, { body }),
  updateEvent: (id, eventId, body) => request('PATCH', `/job-applications/${id}/events/${eventId}`, { body }),
  deleteEvent: (id, eventId) => request('DELETE', `/job-applications/${id}/events/${eventId}`),
  summary: (signal) => request('GET', '/stats/summary', { signal }),
  flow: (signal) => request('GET', '/stats/flow', { signal }),
  statusBreakdown: (signal) => request('GET', '/stats/status-breakdown', { signal }),
};
