# JobTrace — Design System

Visual source of truth for the frontend. Product scope, screens, flows and implementation
rules live in `frontend.md`; this file covers how it looks. If a value isn't here, reuse an
existing one before adding a new one, and update this file in the same change as any CSS edit.

Adapted from the Recall-DSA design system. Unlike that project, this one is static HTML +
Alpine.js + `fetch()` — no server-rendered templates, no htmx.

- All CSS lives in `web/static/style.css` (see the file split in `frontend.md`). No framework, no build step.
- Component CSS references **semantic tokens only** — never raw `--color-*` values or hex codes.
- Status: this spec is **implemented in `web/static/`** and was matched to the clickable mockup approved on 2026-09-21 (the "JobTrace Frontend Mockup" artifact, which is the visual reference; its "Mockup controls" bar is not part of the design). Section 10 lists anything still undecided; update this file when real screens change anything.

---

## 1. Themes

Two themes, switched by `data-theme` on `<html>`:

| Theme | Palette |
|---|---|
| Light | Rose Pine Dawn |
| Dark | Rose Pine Moon |

- **Default:** follows `prefers-color-scheme`. A toggle in the nav overrides it and stores `light` or `dark` in `localStorage` (`jobtrace-theme`). Wrap storage access in try/catch — it can throw.
- **No flash on load:** a tiny inline `<script>` in `<head>`, before the stylesheet, reads the stored value and sets `data-theme` before first paint.
- **CSS shape:** the palette is declared on `:root` (light), again inside `@media (prefers-color-scheme: dark) { :root:not([data-theme="light"]) { … } }`, and again on `:root[data-theme="dark"]`. The duplication is unavoidable in plain CSS; keep the two dark blocks identical.
- Adding a theme = redefining the raw palette only. No component CSS changes.

## 2. Colors

### 2.1 Raw palette (`--color-*`, swapped per theme)

Stock Rose Pine values except the ones in bold, adjusted so text meets WCAG AA (4.5:1). See 2.4.

| Token | Light (Dawn) | Dark (Moon) |
|---|---|---|
| `--color-base` | `#faf4ed` | `#232136` |
| `--color-surface` | `#fffaf3` | `#2a273f` |
| `--color-text` | `#464261` | `#e0def4` |
| `--color-subtle` | **`#6b6785`** (stock `#797593`) | **`#9a96b3`** (stock `#908caa`) |
| `--color-love` (red) | **`#a3536c`** (stock `#b4637a`) | `#eb6f92` |
| `--color-gold` (amber) | `#ea9d34` | `#f6c177` |
| `--color-rose` (pink) | `#d7827e` | `#ea9a97` |
| `--color-pine` (blue) | `#286983` | **`#4f9fc0`** (stock `#3e8fb0`) |
| `--color-foam` (teal) | `#56949f` | `#9ccfd8` |
| `--color-iris` (purple) | `#907aa9` | `#c4a7e7` |
| `--color-highlight-low` | `#f4ede8` | `#2a283e` |
| `--color-highlight-med` | `#dfdad9` | `#44415a` |
| `--color-on-accent` | `#faf4ed` | **`#191724`** |

Stock `overlay`, `muted` and `highlight-high` are left out: nothing references them.

### 2.2 Semantic tokens (defined once on `:root`, never per-theme)

| Token | → Raw | Used for |
|---|---|---|
| `--bg` | `base` | Page background |
| `--surface-bg` | `surface` | Cards, inputs, hover fill on nav/secondary buttons |
| `--text` | `text` | Body text |
| `--muted-text` | `subtle` | Meta, subtitles, hints, table headers |
| `--border` | `highlight-med` | Decorative 1px borders and dividers |
| `--border-control` | `subtle` | Borders of inputs and selects (boundary must be perceivable, 3:1) |
| `--accent` | `pine` | Primary button fill, focus ring, notice accent |
| `--link` | `pine` | Link text |
| `--danger` | `love` | Errors, destructive button |
| `--on-accent` | `on-accent` | Text on any solid `--accent` / `--danger` fill |
| `--tag-bg` | `highlight-low` | Active nav link |
| `--status-applied` | `iris` | Status dot and chart colour (also the "No reply yet", "Still waiting" and "Deciding" stages) |
| `--status-assessment` | `rose` | " (shares the ghosted colour; see 2.5) |
| `--status-interviewing` | `pine` | " (all interview rounds) |
| `--status-offer` | `gold` | " |
| `--status-accepted` | `gold` | " (shares the offer colour; the label tells them apart) |
| `--status-rejected` | `love` | " |
| `--status-withdrawn` | `foam` | " |
| `--status-ghosted` | `rose` | " |

### 2.3 Colour rules

- **Status colour never carries meaning alone.** The dot is always paired with the status text; charts label values directly or via tooltip, never legend-only. (Gold and rose are below 3:1 on the light surface, and the palette fails the chroma floor, see 2.5; the text label is what makes them acceptable.)
- **Selected/active** = solid `--accent` fill with `--on-accent` text.
- No shadows, gradients or alpha colours. The exceptions: opacity on disabled controls, and Sankey links (35% alpha, see Charts).

### 2.4 Verified contrast (WCAG ratios, computed from the values above)

| Pair | Light | Dark |
|---|---|---|
| `--text` on surface / bg | 9.1 / 8.7 | 10.9 / 11.9 |
| `--muted-text` on surface / bg | 5.2 / 4.9 | 5.1 / 5.5 |
| `--link` on surface / bg / tag-bg | 5.9 / 5.6 / 5.3 | 4.8 / 5.3 / 4.8 |
| `--on-accent` on `--accent` | 5.6 | 5.9 |
| `--on-accent` on `--danger` | 4.8 | 6.1 |
| `--danger` as text on surface | 5.0 | 4.9 |
| `--border-control` on surface | 5.2 | 5.1 |

Re-run this check if any palette value changes. Decorative `--border` (about 1.3–1.6:1) is intentional and never used for a control boundary.

### 2.5 Status colour validation

Six status colours were checked (Accepted, added later, reuses Offer's) with the data-viz palette validator (`validate_palette.js`, OKLab ΔE ×100) and assigned to statuses so that neighbouring statuses in the fixed order (applied, interviewing, offer, rejected, withdrawn, ghosted) are always easy to tell apart: the worst adjacent pair is ΔE 15.8 in both themes (floor is 15). The first mapping tried (applied as the neutral grey-violet) failed this check, because that grey sits too close to pine.

Assessment, added later, has no seventh accent to take. It reuses `rose`, the one furthest from the pine of Interviewing beside it in the chart (ΔE 27 light, 21 dark; sharing pine merged the two ribbons into one block, and `foam` is only ΔE 14 from pine). Ghosted keeps `rose` too: the two never meet in the chart. Its other neighbour, Applied, is under the floor (ΔE 13.9 light, 11.9 dark), accepted because every node is labelled. These figures are plain OKLab differences; the colour-blindness checks of the validator were not re-run.

Known limits, accepted because labels are mandatory: the validator's chroma floor fails for pine, foam and iris (Rose Pine's hues are deliberately soft), and gold and rose are under 3:1 against the light surface. Re-run the validator and re-derive the assignment if any status colour changes.

## 3. Typography

Fonts, self-hosted as woff2 in `web/static/fonts/`, `font-display: swap`:

- `--font-sans`: `"IBM Plex Sans", system-ui, sans-serif` — the variable font (weight axis 100–700, we use 400–600): `ibm-plex-sans-latin-wght-normal.woff2`, 46 KB, one file for every weight (three static weights would be 71 KB).
- `--font-mono`: `"IBM Plex Mono", ui-monospace, monospace` — weight 400: `ibm-plex-mono-latin-400-normal.woff2`, 15 KB.

Source: the Fontsource packages `@fontsource-variable/ibm-plex-sans` and `@fontsource/ibm-plex-mono` (both 5.3.0), latin subset only; other scripts fall back to the system stack. IBM Plex is SIL OFL 1.1, so each package's `LICENSE` file ships next to the font files. Preload the sans file.

Mono is for data and code: IDs, dates in tables, raw error text. Never for authored prose (notes are prose).

Dates are calendar dates, shown as `18 Sep 2026` (the app records no time of day), and relative (`today`, `12d ago`) for last update, with the date in a `title` attribute. Counting days uses Asia/Singapore. Date inputs (`type="date"`) use the browser's own picker and locale format, in the usual `.field.short` width.

Type scale (root font-size 16px; weights 400, 500, 600 only):

| Token | Size | Used for |
|---|---|---|
| `--text-xs` | 0.75rem (12px) | Table headers, labels, hints |
| `--text-sm` | 0.8125rem (13px) | Status labels, meta text, subtitles, pagination, secondary UI |
| `--text-base` | 0.9375rem (15px) | Body, inputs, buttons |
| `--text-lg` | 1.25rem (20px) | `h2`, figure values |
| `--text-xl` | 1.75rem (28px) | `h1` |

Numbers that line up in columns or sit side by side (dates, counts, rates, page numbers) use `font-variant-numeric: tabular-nums`. Line-height 1.5 for body, 1.25 for headings. `h1` 600, `h2` 600, brand 600, buttons 500, table headers 500. Notes/prose blocks preserve line breaks (`white-space: pre-wrap`).

## 4. Spacing, radius, layout

Tokens:

- Spacing (4px base): `--space-1` 0.25rem, `--space-2` 0.5rem, `--space-3` 0.75rem, `--space-4` 1rem, `--space-6` 1.5rem, `--space-8` 2rem. Component padding and gaps use only these.
- Radius: `--radius-sm` 4px (buttons, inputs), `--radius-md` 6px (panels, notices). Nothing is fully rounded.

Layout:

- **Page:** `max-width: 1200px; margin: var(--space-8) auto; padding-inline: var(--space-4)`. Never let the body scroll horizontally.
- **Breakpoint:** one, at `640px`. Below it multi-column form rows go single-column, the nav wraps, buttons reach a 2.5rem touch height, and the two applications tables become stacked rows (section 4, Tables); other tables stay plain tables inside `.table-scroll`.
- **Density:** this is a daily-use tool, so it is compact and table-first. Table cells use `padding: var(--space-2) var(--space-3)`; content is left-aligned, with no centered layouts.
- **Primitives** (flex, `flex-wrap: wrap`): `.figures` (gap `--space-4` between rows, `--space-8` across), `.filter-bar`, `.form-actions`, `.pagination` (space-between).
- **Tables** (desktop): wrapped in `.table-scroll` (`overflow-x: auto`); left-aligned, baseline-aligned, 1px bottom borders only, no zebra, no vertical rules.
- **Tables** (under 640px): the applications tables (`table.stack`) turn each row into a flex stack with a 1px bottom border: company and status on the first line, the role on the second, then the dates, each date preceded by its column name from `data-label` (`--text-xs`, muted). Order is set with CSS `order`; the only link is the company, so keyboard order is unaffected. The header row is hidden visually (not `display: none`) and the elements carry explicit ARIA table roles. Other tables, such as the Stats flow table, stay plain tables that scroll sideways.
- **Long text:** `h1`, `h2`, `.subtitle`, `.prose`, `.timeline-title`, `.banner-error` and `td` use `overflow-wrap: anywhere`, so a long name or URL wraps instead of widening the page.
- **Touch targets:** buttons and pagination controls are at least 2.5rem tall at the mobile breakpoint.

## 5. Borders and surfaces

- Two surface levels: page `--bg` and raised `--surface-bg`. No shadows.
- Raised non-interactive surfaces (the error banner) are borderless fills. Interactive and form surfaces (inputs, selects) are bordered with `--border-control`. Dividers use `--border`.
- `.banner-error` has a 3px `--danger` left border.

## 6. Components

**Nav** — brand (links home) + links "Overview", "Applications" and "Stats" + theme toggle. Current page has `.nav-active` (`--tag-bg` fill, `--link` text). Links are `--text`, weight 500, no underline; hover fills `--surface-bg`. The toggle is a small secondary `<button>` with visible text ("Dark theme" / "Light theme", the theme it switches to) and an accessible label ("Switch to dark theme"). The current page link also carries `aria-current="page"`.

**Buttons** — primary (`--accent` fill, `--on-accent` text, no border), secondary (transparent, 1px `--border-control`), danger (`--danger` fill). 4px radius, weight 500. Disabled: `opacity: 0.5; cursor: not-allowed`.

**Form controls** — `input`, `select`, `textarea`: 1px `--border-control`, `--radius-sm`, `--surface-bg` fill, `--text`. Every control has a visible `<label>`. Field errors appear inline beneath the field in `--danger`.

**Figures** (`.figures`, Overview and Stats pages) — a plain inline row of values, not cards: each figure is a value (`--text-lg`, 600, tabular) over a label (`--text-sm`, `--muted-text`), no fill, no border. Wraps on narrow screens.

**Status** (`.status`) — a leading 8px dot in `--status-<name>` followed by the label in `--text`, `--text-sm`/500. No background, border or rounded container. Interviewing reads "Interviewing · R2" using `current_round`. The dot is a circle; "nothing is fully rounded" refers to containers, not the dot.

**Status colour** — one rule per status sets `--status-color` from `[data-status]`, and the status dot, the timeline dot and the bar fill all read it.

**Status list** (`.status-list`, Overview) — the current-status counts as a readable list, not a chart: an auto-fill grid (columns at least 11.5rem, list at most 44rem wide) of rows, each with the status indicator at `--text-base` on the left, the count on the right in `--text-lg`/600 tabular figures, and a 1px `--border` line beneath.

**Status bars** (`.bars`, Stats) — one row per status, in the order the API returns: status indicator (8.5rem column), a 6px `--radius-sm` track in `--border` with a fill in the status colour scaled to the largest count, and the count right-aligned, bold and tabular. Built in plain HTML/CSS, not Plotly.

**Timeline** (detail page) — vertical list of events, newest last; each item has a dot in the status colour on a 1px `--border` line (the dot has a 3px `--bg` border to open a gap in the line; no shadow), the event title ("Interview 2"), date (mono), and notes (prose). Every event except "Applied" has a small secondary "Edit" button, which opens a `.form` under the event (date, notes, Save and Cancel). The "Undo" button (which deletes the event) appears only on the latest one when there is more than one, and is small and secondary too. The add-update form sits below the timeline.

**Detail** — the header holds the company (`h1`), the role beneath it, and small secondary Edit and Delete buttons on the right; below it a `.facts` row (Status, Applied, Last update: `--text-xs` muted label over the value, mono for dates). Then Timeline, the add-update form (`.form`: fields stacked, 40rem wide, starting with the **Choice buttons**), and the application notes. Deleting the application uses the same inline **Confirm** as an event.

**Choice buttons** (`.choices`) — radio buttons drawn as buttons under a small muted legend, wrapping: outlined in `--border-control`, filled `--accent` with `--on-accent` text when chosen, with the usual focus ring. The radio itself is invisible but covers its button, so keyboard, clicks and the `required` message are native.

**Forms** (`.form`) — labels above fields, an optional-notes hint in muted text, invalid fields get a `--danger` border and an inline message; a refusal from the server appears as an error banner above the fields and the button becomes usable again.

**Applications list** — a plain table: company (the link), role, status, applied date (mono), and last update (relative, mono, muted, date in `title`). The whole row is clickable. On phones each row becomes a stack (section 4).

**Filter bar** — Company and Role text inputs, a status select, applied-after and applied-before date inputs, and a Clear button. Wraps.

**Pagination** — "N applications" (`.meta`) left; "Page X of Y" with Previous/Next secondary buttons right, disabled at the ends. Page size is fixed at 20.

**Messages**
- `.field-error` (`--danger` text) under a field; a full-width `.banner-error` for a failed load (with a Retry button), a refused save or delete, or a page that could not refresh after a save.
- **Loading:** a `.meta` line ("Loading…") in place of the content, with `aria-busy="true"` on the region. No spinners, no skeletons in v1.
- **Empty:** a plain paragraph in place of the table or chart, with a link to the next action ("No applications yet — add one").
- **In flight:** a submitting button is disabled and its label changes ("Saving…").

**Confirm** — inline, not a native dialog: the Delete or Undo button is replaced in place by "Undo this update?" (or "Delete this application and its history?") with a danger Undo or Delete and a secondary Cancel, announced with `role="alert"`. Focus moves to Cancel when the question appears and returns to the button on Cancel (or to the Timeline `h2`, which has `tabindex="-1"`, after an event is deleted); headings focused this way show the ring only for keyboard users, like the `h1`.

**Charts (Plotly)**
- Plotly cannot read CSS variables. Read the resolved token values with `getComputedStyle(document.documentElement)` when rendering and re-render when the theme changes.
- Transparent paper and plot background, font family `--font-sans`, text colour `--text`, gridlines `--border`, `displaylogo: false`, `responsive: true`.
- **Sankey only:** Plotly draws the Sankey and nothing else; the status breakdown is plain HTML (Status bars). Pin Plotly to `2.35.0` (verify any pin resolves before relying on it).
- Node colour = the stage's `--status-*` token; `waiting` uses `--status-applied` and `accepted` uses `--status-offer`. Node thickness 14, no node outline. Labels put the count first, in bold ("**8** Assessments"), 15px in `--text`, with a text-shadow halo in `--bg` (the same colour stacked three times at 3px blur) because they sit on translucent ribbons. The halo is on the labels only (the trace's `textfont`): on the hover box it blurred the text.
- Node positions are ours, not Plotly's: see `frontend.md`. Height 140 to 440px by the number of applications (18px between the nodes of a column), columns at least 170px, scrolling sideways inside its own box.
- The hover box is `--surface-bg` with a `--border-control` border and `--text`, whatever the ribbon under it.
- **Links are coloured by their destination node** at 35% alpha, so bands leaving the same node stay distinguishable and overlapping flows stay legible.
- Hover shows counts: a node shows its label and "N applications" on a second line; a link shows "<from> → <to>" and "N applications". Stage labels are formatted for display (the stages applications pass through are plural, "Interviews", or singular for a count of 1; `waiting` is "No reply yet" from Applied, "Deciding" from Offer, else "Still waiting"; from Offer, `withdrawn` is "Declined" and `rejected` "Offer pulled").
- Label values directly (or in the tooltip); do not rely on colour or a legend alone.
- **If the chart cannot be drawn** (the script did not load, or Plotly threw), the chart area is replaced by a `.meta` line, "Couldn’t draw the chart, so the flow is shown as a table only.", with a small secondary Retry button. The flow table below it carries the same data.

## 7. Interaction states

| State | Treatment |
|---|---|
| Hover, filled buttons | `filter: brightness(1.1)` |
| Hover, nav links / secondary buttons | `--surface-bg` background |
| Keyboard focus, everything | Global `:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px }` |
| Disabled | Opacity 0.5, `cursor: not-allowed` |
| Active nav | `--tag-bg` fill + `--link` text, plus `aria-current="page"` |
| Route change | Focus moves to the new page's `h1` (given `tabindex="-1"`), `document.title` updates, and the page scrolls to top; not on first load. The `h1` shows the focus ring only for keyboard users (`:focus-visible`). |
| Selected (segmented controls, if added) | Solid `--accent` fill with `--on-accent` text |

**Motion** — inside `@media (prefers-reduced-motion: no-preference)` only:

- Hover feedback: `filter` and `background-color`, 0.15s.
- Theme change: the toggle adds a `theme-transition` class to `<html>` for about 250ms; while it is present, `background-color`, `color` and `border-color` transition over 0.2s. There is no permanent `transition` on `*`.
- Nothing else animates in v1. No animation library.

## 8. Anti-patterns

This must not look like a generic SaaS template. Do not add:

- Gradients, shadows, glass/blur effects, glow, or decorative background shapes.
- Emoji, or an icon on every button or nav item. (There are no icons in v1.)
- Tinted or fully rounded pill badges, or large uniform border radii.
- A grid of big-number KPI tiles, sidebars, or a centered hero.
- Greetings, exclamation marks, or marketing-style copy. Copy is plain and specific.
- Generic font stacks (Inter, system-ui as the primary face) or more than the two families above.
- Colour used for decoration. Colour marks status and the accent marks the primary action, focus and the current page; everything else is neutral.

Also absent: images, third themes, any CSS framework.

## 9. Rules for future frontend work

1. Use semantic tokens; add a new one only when a new *purpose* appears, mapped onto an existing raw colour.
2. Any new theme redefines the raw palette only, and re-runs the contrast check in 2.4.
3. Reuse an existing component, size, spacing or radius token before adding one; record additions here.
4. Colour is never the only carrier of meaning, and is never decorative.
5. Any element with a custom `display` that is toggled via `hidden` needs its own `[hidden] { display: none }` rule. Elements toggled by Alpine's `x-show` before init need `[x-cloak] { display: none !important }`.
6. New motion goes inside the `prefers-reduced-motion: no-preference` block.
7. Control boundaries use `--border-control`; `--border` is decorative only.

## 10. Undecided

Nothing at the moment. (The mobile table was decided on 2026-12-18: stacked rows for the applications tables, because five columns do not fit at 390px; see `DESIGN_DECISIONS.md`.)
