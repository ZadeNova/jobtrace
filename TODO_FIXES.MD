# TODO fixes

Findings from the full review on 2026-12-17 (commit `9c6a357`) that haven't been discussed yet.
Items marked **Done** are implemented.
Security and reliability are in [code_review_fixes.md](code_review_fixes.md). "Before deploy"
marks the items suggested as blockers for the Pi.

## Dependencies and builds

| ID | Severity | Item | Why it matters | Before deploy |
|---|---|---|---|---|
| DEP1 | High | **Done.** Upgrade Go (1.26.12) and `x/net` (0.65.0) | Known vulnerabilities the code can reach, including a server crash | Yes |
| DEP2 | Medium | **Done.** Pin Docker images | The same files can build something different later | Yes |
| DEP3 | Medium | **Done.** Pin the Go toolchain, the CI actions and CI's Postgres service image (`postgres:16`); update the actions | Builds aren't reproducible; a tag can be repointed | |
| DEP4 | Low | **Partly done** (Go modules, 2026-12-21; Plotly 2.35.0 to 4.3.1 not tried; Alpine and Docker images not checked). Update modules and libraries | Easier in small steps. Plotly is a major jump, so re-test the Sankey | |
| DEP5 | Low | **Done.** Dockerfile tidy-up (`-trimpath`, base image tags, `Dockerfile` filename) | Smaller, cleaner image | |

## Observability

| ID | Severity | Item | Why it matters | Before deploy |
|---|---|---|---|---|
| OBS1 | Medium | **Done.** Recover and record panics | The worst failures don't reach the error panel or metrics | |
| OBS2 | Medium | **Done.** Exclude Prometheus scrapes from dashboard panels | Error rate and latency are misleading | |
| OBS3 | Medium | **Done.** Don't log cancelled requests as errors, or count them as server errors (they are a 499) | False errors hide real ones | |
| OBS4 | Low | **Done.** Collect only JobTrace's container logs | On the Pi it would also collect recall-dsa's and the monitoring logs | Yes |
| OBS5 | Medium | **Done.** "Rate (per-route)" panel has a saved override hiding every real route | The panel shows none of the real traffic | |
| OBS6 | Low | From the third review. **With the Pi deployment.** Dashboard queries have no `job` selector | On the Pi's shared Prometheus, another target with the same metric names would be mixed into the panels. Add it once the job name is fixed | |

## Backend logic

| ID | Severity | Item | Why it matters |
|---|---|---|---|
| API1 | Medium | **Done** (migration 000007). Allow setting application and event dates | Past applications and interviews can't be recorded |
| API2 | Low | **Done.** Huge page numbers and NUL characters cause a 500; no length limits | Bad input should get a clear 400 |
| API3 | Low | **Done.** Unknown JSON fields are ignored; text isn't trimmed | A typo looks like a successful update |
| API4 | Low | **Done.** Escape `%` and `_` in search | They act as wildcards |
| API5 | Low | **Done.** POST to an unknown path returns 405 | It should be a JSON 404 |
| API6 | Low | **Done.** Related reads aren't in one transaction | Totals and rows can disagree |
| API7 | Low | **Done.** Offer rate of interviews can exceed 100% | Offers without an interview are counted |
| API8 | Low | **Done** (migration 000006). Database allows a missing round number or empty company | Manual edits can break the flow chart |
| API9 | Low | **Won't fix.** `PATCH` can't set `notes` back to null | A missing value and `null` both mean "leave unchanged"; the frontend clears notes by sending `""` |
| API10 | Low | **Decided: no rules.** Any status can follow any other | Loops are legitimate (a rejection reversed) and the Sankey draws them; see `DESIGN_DECISIONS.md` |
| API11 | Low | From the third review. **Not doing for now.** The API takes dates as `2026-12-01` but returns them as `2026-12-01T00:00:00Z` | A client cannot send back what it read. The only client, the frontend, takes the first ten characters; changing it changes every response |

## Frontend

| ID | Severity | Item | Why it matters |
|---|---|---|---|
| UI1 | Medium | **Done.** Chart drawing errors aren't caught | The page says "Loading" forever |
| UI2 | Low | **Done.** Long names and URLs don't wrap | The page scrolls sideways on phones |
| UI3 | Low | **Done.** Keyboard focus is lost after confirming a delete | Harder with a keyboard or screen reader |
| UI4 | Low | **Done** (decided, no code change: the supported browsers are listed in `frontend.md`). Data doesn't load on older browsers | For example iOS Safari before 17.4 |
| UI5 | Medium | **Done.** Applications table is clipped at phone width | Status is cut off and dates are off screen |

## Tests, CI, code and docs

| ID | Severity | Item | Why it matters |
|---|---|---|---|
| QA1 | Low | **Done** for handlers, filters, funnel, migrations and probes (statement coverage 56% to 81%); frontend tests skipped on purpose (no Node). Missing tests (handlers, filters, migrations, frontend) | Changes can break things unnoticed |
| QA2 | Low | **Done.** Fragile test setup (shared database, hardcoded host) | Flaky or machine-dependent results |
| QA3 | Low | **Done.** CI has no vulnerability scan, static analysis or image build | DEP1 went unnoticed |
| QA4 | Low | **Done.** Static analysis warnings and repeated code | Harder to maintain |
| QA5 | Low | **Done.** Add `.gitattributes` with LF line endings | Windows, WSL and Linux disagree about the files |
| QA6 | Low | **Done.** Ignore `RESUME_BULLETS.md` | `git add .` would publish personal notes |
| DOC1 | Low | **Done.** README says there is no concurrency | It's false |
| DOC2 | Low | **Done.** Outdated notes (Plotly version, Sankey loops, out-of-scope list in `CLAUDE.md`) | Docs should match the code |
| DOC3 | Low | **Done** (already corrected in the `CLAUDE.md` rewrite; no other doc repeats it). `CLAUDE.md` implies OpenTelemetry feeds Prometheus | It only does traces; matters for resume wording |
