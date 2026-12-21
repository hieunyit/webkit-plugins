# CronHub fixture demo

Run `npm ci` and `npm run dev` from this directory, then open
`http://localhost:5173/cronhub/jobs`. The navigation opens Jobs, Executions, Discovered schedules,
and Runners. Links preserve filters, page number, and locale. A static host serving
the production build must return `dist/index.html` for `/cronhub/*` routes.

The sample data includes two schedules with the same name on different machines,
an offline runner, equal and differing predictions, and cases with insufficient or
unavailable preview evidence. The preview uses a fixed comparison window per
fixture so results stay reproducible. Add `?demo=empty`, `?demo=error` (then retry),
or `?demo=denied` to a list URL to inspect its corresponding load state.

In the Daily summary job, open Draft preview to compare temporary form changes
with the published revision. The form selects catalog items and registered
targets. Schedule input checks field count; occurrence calculation is separate.
The history shows read-only revisions and sample approval events. Executions
show target snapshots, per-target attempts, and independent archive status.
Reloading resets the preview. Live logs and approval actions need host integration.

The Webkit module is exported as the default from `src/index.ts`; it registers
`/cronhub/jobs`, a permission-gated navigation item, vi/en strings, and a typed
status query using the authenticated host API client. Its current host page is
read-only because the CronHub API exposes status and runner-scoped observations,
not job or runner administration. Job, runner list, and preview evidence in the
standalone Vite demo still come from fixtures.

Run `npm run build` for the typecheck and production bundle. Run
`npx playwright install chromium` to provision the browser, then `npm test`
to verify navigation, preview evidence, load states, Vietnamese, keyboard and
mobile behavior, and that discovery interactions send zero mutation requests.
