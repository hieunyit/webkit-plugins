# CronHub Webkit module

The module entry is `src/index.ts`. It registers `/cronhub/jobs`, loads the
`cronhub` vi/en namespace, and calls the authenticated Webkit API client. The
page shows live backend status and can query persisted observations by the
user-provided CronHub group and runner IDs. It has no demo reader or seeded UI
data.

Frontend TypeScript compilation and bundling run as part of the Webkit host
integration in `../scripts/compose-test.sh`; the test stack uses the same
plugin module shipped by `plugin.yaml`.
