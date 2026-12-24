# JobTrace Frontend — Brief for Claude Code

This is a scoping document. Read it fully before changing any frontend code. It supersedes
nothing in `CLAUDE.md`, and covers only the frontend.

Division of labour: this file covers scope, screens, flows, decisions and implementation
rules. `design.md` covers how it looks (themes, tokens, typography, components). Read both
before touching frontend code, and update the relevant one in the same change.

## Context

JobTrace's backend (Go, `net/http`, Postgres) already exists. This brief scopes a
frontend so I can actually use the tool day-to-day as I start applying to jobs, and
so the tool has something visual/usable beyond curl.

## Stack decision (final — do not substitute)

- **Plain HTML + CSS + vanilla JS.** No React, no Vue, no JSX.
- **Alpine.js 3.17.3**, self-hosted at `web/static/vendor/` (the standard build, 56 KB, 20 KB
  gzipped). Chosen over raw JS specifically to handle reactive state (`x-data`, `x-for`,
  `x-show`, `x-model`) for the list/detail/form views without hand-rolled DOM-diffing and
  view-switching logic. The standard build evaluates expressions with `new Function`, so a
  strict Content-Security-Policy added later would need Alpine's separate CSP build.
- **Plotly.js 2.35.0**, from a pinned cdnjs `<script>` with an SRI hash, for the Sankey only.
  Loaded lazily the first time the Stats page opens, never on other pages. The full bundle is
  the only one verified to contain Sankey (4.5 MB, 1.3 MB gzipped), and Go's file server does
  not compress, so it stays on the CDN and off the Pi. Consequence: the Stats chart needs the
  client to have internet access. (Newest Plotly on cdnjs, checked 2026-12-18, is 4.3.1;
  moving there is a major jump, listed in `PLAN.md`, and means re-testing the
  Sankey.) SRI: `sha384-TAqBiqItCr14J//ULLD26bSQ8Z6uPnlisSwkvWaqP8SCSiDkgR8jNknuAv8uxSOT`.
- **No htmx.** Alpine plus `fetch()` against the existing JSON API. htmx expects HTML
  fragments from the server; adopting it would mean a second, HTML-rendering API surface in Go.
- **No Node, no npm, no build step of any kind.** This is a hard constraint, not a
  preference — do not introduce a bundler, TypeScript compiler, or any tool that requires
  `node_modules`.
- No CSS framework (no Tailwind). Hand-written CSS following the token system in `design.md`.
- Every pinned version must be checked to resolve (request the URL and expect a 200;
  Plotly `2.35.0` does resolve). Self-hosted vendor files and fonts are plain files under
  `web/static/`, so there is still no build step.

## Architecture

- Static files (`index.html`, `style.css`, `app.js` or similar) are served by the
  **same Go binary and port** as the API — `http.FileServer` over `web/static/` for `/`,
  API handlers under `/api`. Same origin, so `fetch()` calls need no CORS config. Static
  responses carry `Cache-Control: no-cache`, and an unknown `/api/...` path returns a JSON
  404 whatever the method (not the file server's plain text, and not a 405). A real route used with the
  wrong method still gets 405. The Dockerfile copies `web/` into the image.
- All data operations go through **existing JSON API endpoints** via `fetch()`.
  Check `internal/handler/` for the actual current route names/shapes rather than
  assuming — don't invent endpoint paths. The API lives under `/api`; `/healthz`,
  `/readyz` and `/metrics` stay unprefixed. Current routes:
  - `GET/POST /api/job-applications`, `GET/PATCH/DELETE /api/job-applications/{id}`
    (PATCH edits company, role, notes and `applied_at`; create takes `applied_at` too; list accepts `status`, `company`,
    `role_title`, `applied_after`, `applied_before`)
  - `POST /api/job-applications/{id}/events`, `DELETE /api/job-applications/{id}/events/{event_id}`,
    `PATCH` on the same path (changes `notes` and `occurred_at` only; `409` for the `applied` event)
    — an application's status is derived from its latest event, so changing status
    means logging a new event (the body takes an optional `occurred_at`, a `YYYY-MM-DD` date)
  - `GET /api/stats/summary` (totals + interview/offer rates), `GET /api/stats/flow`
    (`{from, to, count}` edges; the stages are `applied`, `assessment`, `interviewing` (all rounds
    together) and `offer`, then how it ended, or `waiting` where it has not, so every path ends
    somewhere)
  - `GET /api/job-applications/{id}` also returns `next_statuses`, what may be added now (`[]` once
    the application has ended). The statuses and their order are in `internal/db/status_order.go`; a
    status that cannot follow the latest one is a `409`.
- Charts consume the stats endpoints' output directly, so chart-side logic should
  stay thin.

## Screens and flow

Hash-routed single page; the top nav links Overview, Applications and Stats and holds the
theme toggle (light/dark, see `design.md`). Frontend routes are hash-based, so they never
collide with the `/api` paths.

| Route | Screen | Contents |
|---|---|---|
| `#/` | Overview | Text-first "where things stand" page; see below. No charts, so Plotly is not loaded. |
| `#/applications` | Applications list | Filter bar, table (company, role, status, applied date), pagination, "Add application". Row click opens detail. Read-only. |
| `#/applications/new` | Create | Company, role, applied-on date, notes. |
| `#/applications/{id}` | Detail | Header (company, role, current status, applied date, Edit and Delete), event timeline, add-status-update form, application notes. |
| `#/applications/{id}/edit` | Edit | Company, role, applied-on date, notes (what `PATCH` supports). |
| `#/stats` | Stats | Large Sankey (the main visual), interview/offer rates, status breakdown chart. The only page that loads Plotly. |

### Overview (`#/`)

Answers "what is happening with my job search right now?" using existing endpoints only (all under `/api`):

- Header "Overview" with an "Add application" button.
- Figures row from `/api/stats/summary`: Applications (total), Interviewed, Offers, Interview
  rate. "Interviewed" means ever reached an interview; do not label it "Interviewing",
  which means current status.
- Current status: counts from `/api/stats/status-breakdown` as a readable text list (status
  dot + label, large bold count, aligned in columns), not bars; the bars live on the Stats page.
- Recent applications: the five newest, from `GET /api/job-applications?page_size=5`, with a
  "View all applications" link.
- Empty state: "No applications yet." with an Add application button.

### Applications list

- Columns: company, role, status (+ round, e.g. "Interviewing · R2"), applied date, and last
  update (relative, e.g. "12d ago", the date on hover; from `status_updated_at`, which is the date of
  the newest event).
- Filter bar: Company and Role text inputs (partial, case-insensitive match), a status
  select, and applied-after / applied-before date inputs. Company and Role are ANDed by the
  backend, so there is no single combined search box.
- Shows "N applications" from the response `total`. Pagination is Previous/Next with
  "Page X of Y", fixed page size 20.
- The filter bar is hidden only once the API has answered, with no filters set, that there are no
  applications. It stays through a search with no match and a filter the server refuses (such as over
  200 characters), with the cursor where it was.
- No sorting in v1: the backend has no sort parameter and sorting one page client-side
  would mislead.

### Detail

- Timeline of real events only, oldest first, each with status, round (as returned by the
  server), date and event notes. No placeholder or "pending" future steps: statuses are not
  a linear pipeline.
- Delete control only on the latest event when there is more than one, confirmed inline (the
  button reads "Undo" and is replaced by "Undo this update? Undo / Cancel"); show the server's `409`
  message if it still refuses. The client never calculates or previews round numbers;
  the round appears after the event is created.
- Edit on every update except "Applied" (the application's own Edit changes that date): an inline
  form under it with the date and notes, one open at a time, Escape or Cancel to close. The date
  input is limited to the dates of the updates before and after it (today after the latest), and the
  server enforces the same. The status is not editable; that is Undo. A refusal is shown in the form,
  which keeps what was typed. Focus moves to the date when it opens and back to Edit when it closes.
- Add-status-update: an inline form on this page ("What happened?" buttons, a Date input, optional
  notes). There is one button for each of the server's `next_statuses`, worded as an event ("Got an
  interview", "Got another interview", "I withdrew"; after an offer "Accepted", "Declined", "Offer
  pulled"). Choosing one saves nothing until "Add update"; one is required, and none is chosen after
  an add or an undo, so a second click cannot add the same update twice. Once the application has
  ended, the form is replaced by a line saying it is closed and that undoing the latest update
  reopens it. The
  date defaults to today (Singapore), has `max` today and `min` the newest update's date, and goes back
  to today after a successful add. Inline error on failure, such as a date before the previous update
  (`409`), whose message comes from the server.
- Application notes are shown below the timeline; delete-application is confirmed inline the same way.

### Stats

- Sankey: laid out like the job-search diagrams people post, to be readable in a screenshot.
  Applications move right, one column per stage (Applications, Assessments, Interviews, Offers, then
  what became of the offers); a stage nobody has reached gets no column. Interview rounds are one
  stage (each application's timeline still shows them). What stopped at a stage ends in the next
  column with its own node: "No reply yet" (straight from Applied) or "Still waiting", Rejected,
  Ghosted, Withdrawn. An offer ends as Accepted, Deciding, Declined or Offer pulled. Every node
  shows its count, first and in bold. Hover shows the path and count. It shows counts only, no
  company names. "Save as image" under it downloads the chart as a PNG at twice the size, on the
  page's background in the current theme. The picture uses the computer's own font: it cannot load
  the page's.
- Rates: interview rate, offer rate of total, offer rate of interviews.
- Status breakdown chart from `/api/stats/status-breakdown`.
- Empty analytics: a plain explanation instead of empty charts.

## Decisions

- **Route changes are announced.** On every hash route change (not first load) focus moves
  to the new page's `h1`, `document.title` updates, and the active nav link gets
  `aria-current="page"`, so keyboard and screen-reader users keep their place.
- **Applications tables become stacked rows on phones** (under 640px, Overview's recent list and the
  Applications list): company and status on the first line, the role under it, then "Applied" and
  "Last update" with their labels. The header row is hidden visually but kept, and the markup sets
  explicit ARIA table roles because changing `display` on table elements can drop table semantics in
  some browsers. The flow table on Stats stays a plain scrolling table.
- **Long text wraps.** Names, roles, URLs and notes break anywhere (`overflow-wrap: anywhere`) instead of
  making the page scroll sideways.
- **The list shows a "Last update" column** (relative, from `status_updated_at`), because
  the daily question is "who should I follow up with?".
- **Deletes are confirmed inline**, not with `confirm()`, so the confirmation is accessible,
  consistent and works in any environment. Because the confirmation swaps one set of buttons for
  another, `detail.js` moves keyboard focus itself: to Cancel when the question appears, back to
  the Delete or Undo button on Cancel or if the server refuses, and to the Timeline heading after an event
  is deleted (deleting the whole application navigates, and the router focuses the new page's `h1`).
- **Supported browsers: the last two years of iOS Safari and Chrome**, in practice Chrome 116+ and
  Safari / iOS 17.4+. The floor comes from `AbortSignal.any()` in `api.js` (Chrome 116, Safari 17.4;
  `AbortSignal.timeout()` is older). On an older browser every data request fails before it is sent,
  so every page shows "Something went wrong". There is deliberately no fallback.
- **Hash routing** (not the History API): `http.FileServer` would 404 on a path like
  `/applications/12` unless a fallback handler were added to Go. Hash routing keeps the
  browser back button, refresh and bookmarks working with no server change.
- **Overview and Stats are separate pages.** Overview is a light text-first landing page
  (no chart library); Stats holds the Sankey and charts, so the Sankey exists in one place.
- **Events are logged on the detail page only,** via an inline form (no modals or drawers
  in v1). Create and edit are their own routes. List rows stay read-only.
- **Events can be undone and edited** on the timeline. "Undo" deletes the latest one, behind a
  confirmation. "Edit" changes an event's notes and date; a wrong status is undone and added again.
- **Event deletion is restricted server-side** (built): only an
  application's latest event can be deleted, and never its only event; otherwise `409`.
  This avoids round-number gaps and a null `current_status`. The check and the delete must
  be atomic. The UI shows the delete button only on the latest event (when there is more
  than one), but the server is what enforces the rule.
- **Status breakdown is computed in the backend** via `GET /api/stats/status-breakdown` (built),
  returning `[{status, count}]` for each application's current (latest-event) status, only
  for statuses that have at least one application. Consistent with `/api/stats/summary` and
  `/api/stats/flow`; the frontend does no counting.
- **The list is paginated server-side** (built): `page` (default 1)
  (1 to 1,000,000; above that is a 400) and `page_size` (default 20, capped at 100), combined with
  the existing filters, sorted by
  `applied_at DESC, id DESC`. The response becomes an envelope `{items, total, page, page_size}`
  (`total` respects the filters), which changes the current bare-array shape. The UI uses
  a fixed page size of 20 with previous/next controls and no page-size selector.
- **The API limits text** (a 400 whose message names the field): `company` and `role_title` 200
  characters, `notes` 10,000 (on an application or an event), counted in characters. A NUL character or
  bytes that are not valid UTF-8 are refused too, in the search parameters as well. The form fields do
  not set `maxlength`, so an over-long value comes back as that 400.
- **A request body with a key the API does not take is a 400** whose message names the key
  (`unknown field "compnay"`), for create, update, add-event and edit-event, so a typo is not a silent no-op. The
  frontend sends only known keys. (`encoding/json` matches key names case-insensitively, so `Company`
  is still accepted as `company`.) Anything after the JSON value is a 400 too. The API trims `company`
  and `role_title` before checking and storing them; `notes` is stored as typed.
- **Search text is not a pattern:** `%`, `_` and `\` in `company` and `role_title` match themselves.

- **Dates only, in Asia/Singapore (SGT).** The API stores calendar dates (`applied_at`, and each
  event's `occurred_at`), with no time of day. Single-user app, so the timezone is a constant, not
  the browser's: `formatDate` and `isoDate` in `format.js` are built on `Intl.DateTimeFormat` with
  `timeZone: 'Asia/Singapore'`. A date is serialised as midnight UTC, which is the same day in SGT.
  `isoDate()` is today in SGT as `YYYY-MM-DD`, the default and `max` of the date inputs (the API
  refuses a date after its own today). Edit sends `applied_at` only if it was changed. Coming back
  to the page (`visibilitychange` or window `focus`) refreshes the inputs' idea of today, and moves a
  date the user has not picked to it, so a tab left open past midnight does not log yesterday. A tab
  that stays in front with no focus change over midnight is not covered. Date inputs
  show the browser's locale format whatever the page's display format is.

- **Built as native ES modules, no build step.** `app.js` (shell, theme, routing), `router.js`,
  `api.js`, `format.js`, `page.js` (focus, title and coming-back-to-the-page helpers), and one file per view:
  `overview.js`, `list.js`, `detail.js`, `form.js`, `stats.js`. `app.js` registers them with
  `Alpine.data(...)` on `alpine:init`; its module script comes before the deferred Alpine script.
  The markup for every view lives in `index.html` as an `x-if` block per route. API text is
  only ever shown with `x-text`, never `x-html`.
- **List state lives in the URL** (`#/applications?status=&company=&role=&after=&before=&page=`),
  so Back restores filters and page, and a filtered list can be bookmarked. Invalid values in the
  URL are ignored.
- **Detail and form views are keyed on the application id** (`x-for` over `[route.id]`), so editing
  the id in the address bar re-creates the component instead of leaving the old application on screen.
- **Notes.** The API treats an omitted or `null` notes field as "leave unchanged", so it cannot
  clear notes. The edit form sends the trimmed text, and clearing sends `""`; the detail page hides
  the Notes section when the text is empty. Add sends no `notes` key when the field is blank.
  Company and role are trimmed before sending (the server trims them as well); empty ones are caught
  client-side and by the server. An empty "Applied on" date is caught client-side too.
- **Deleting stays honest about races.** After any add or delete the detail page re-fetches
  rather than patching local state, so round numbers and current status are always the server's.
  If the server refuses a delete (`409`, another tab added an event), its message is shown and the
  timeline refreshes. The message goes when the next action starts. If a refresh after a write fails,
  a separate banner says the page may be out of date.
- **The flow chart places its own nodes** (`layoutFlow` in `stats.js`, Plotly's `arrangement:
  'fixed'`), because Plotly's automatic layout crossed ribbons. Each stage's ends sit beside it, and
  each stage starts below the ribbons that skip over its column, with a gap, so those run along the
  top without crossing or merging. The one crossing left: an offer straight after an assessment,
  while others went on to interviews. One application is at most 70px tall (the chart is 140 to 440px, taller only
  for many ends in one column), and columns are at least 170px wide: the chart scrolls sideways on a
  narrow screen, and the page does not.
- **Stats.** Plotly is injected with the pinned URL and SRI hash the first time the page opens and
  never on other pages. If the CDN is unreachable, or Plotly throws while drawing, the chart area says
  "Couldn’t draw the chart, so the flow is shown as a table only" with a Retry, and the rest of the page
  still works (an uncaught draw error used to leave "Loading the chart…" up forever). The Sankey is drawn with the mode bar hidden; a "Show the flow as a table"
  disclosure lists the same edges as text. The chart redraws when the theme changes (it resolves the
  CSS tokens at draw time) and is purged when the page is left.

## Scope (v1)

- List view: table of applications (company, role, status, date, etc.)
- Detail view: full record for one application
- Create/edit form
- Delete (with confirmation)
- Status breakdown chart + Sankey funnel of application stages
- Light/dark theme toggle (defaults to the OS setting, persisted in `localStorage`)
- Loading, error (with retry), empty and in-flight states for every fetch
- Responsive down to mobile (one breakpoint, 640px; the applications tables become stacked rows);
  visible keyboard focus states

## Explicit non-goals

- **Grafana is not part of this.** Grafana stays scoped entirely to M3's observability
  stack (metrics/logs/traces about the API's runtime behavior). No job-application data
  flows through Grafana. Don't conflate the two.
- No user accounts/auth — single-user tool.
- No animation library — use plain CSS `transition`/`@keyframes` unless a specific
  animation genuinely can't be done in CSS (flag it if so, don't just add a library).

## Suggested file split

Implemented in `web/static/`: `index.html`, `style.css`, the modules listed under Decisions
(the Plotly setup lives in `stats.js` rather than a separate `charts.js`), `fonts/` (self-hosted
IBM Plex woff2) and `vendor/` (Alpine). The theme-init script stays inline in `index.html`'s
`<head>` so it runs before first paint.

## Implementation rules (Alpine + Plotly)

Known failure modes for this stack; treat as rules.

- Keep real logic in named functions in `app.js`/`api.js`, not in HTML attribute strings —
  attributes fail silently at runtime and can't be tested.
- Add `x-cloak` (with `[x-cloak] { display: none !important }`) to anything shown or hidden
  by Alpine, or it flashes before init.
- Every `x-for` gets a `:key` (the record `id`) and a single root element in its template.
- Use `x-show` for content that must keep state (e.g. the log-event form); `x-if` destroys
  and rebuilds it.
- Guard against stale responses: with hash routing and pagination, a slow earlier request
  can overwrite a newer one. Use `AbortController` (or a request counter) in `api.js`.
- Mutate reactive arrays/objects through Alpine's proxy, not through a plain reference
  kept outside it, or the UI won't update.
- Numeric inputs bound with `x-model` need `.number`.
- Keep Plotly data out of Alpine's reactive state (plain variables, or `Alpine.raw()`), and
  call `Plotly.purge()` when leaving the Stats page. Verify any reduced Plotly bundle
  includes Sankey before using it.
- Load Plotly only when the Stats page is first opened.
- Wrap all `localStorage` access in try/catch.

## Design direction

Rose Pine, light (Dawn) and dark (Moon), IBM Plex type, flat two-surface layout. Full spec in
`design.md`.

## Process notes for Claude Code

I'm not trying to learn frontend deeply here: I'll give the design direction and functional
requirements, and want it implemented well. Explain frontend work when I ask. Still flag
anything genuinely consequential (e.g. if an API shape doesn't
support something the frontend needs) rather than working around it silently.
