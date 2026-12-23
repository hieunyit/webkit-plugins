# CronHub Webkit module

Frontend of the CronHub plugin. The entry is `src/index.ts` (routes, nav, i18n bundles); see the
"Frontend" section of [../README.md](../README.md) for routes, permissions and behaviour.

```
src/
  index.ts            routes and module definition
  pages/              lazy route pages (hub tabs, job and execution detail, single-record reads)
  tabs/               tab bodies (jobs, scripts, executions, runners, settings, dashboard)
  components/         dialogs, badges, revision history/diff
  api/                typed client, write actions, useCronHubMutation, permissions
  hooks/ lib/         enrollment token, formatting, labels, validation, paging helpers
  testing/            test harness (tests only)
api/                  generated schema.d.ts / schema.zod.ts (do not edit)
i18n/                 vi.json, en.json (same keys)
```

Build, lint, i18n, budget and unit tests run inside a Webkit checkout through
`scripts/test-webkit-host.sh`; the unit tests are `*.test.ts(x)` files next to the code.
