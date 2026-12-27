# 03: Pi sync and "Sincronizza ora"

Status: ready-for-agent
Blocked by: None (code against the spec's Worker API with an `httptest` fake Worker)

## Behaviour

From Impostazioni, a household member presses "Sincronizza ora" and everything waiting in the Emergency inbox becomes ordinary Expenses and Incomes. (Stories 9–14 except the daily timer, which is 04; story 18.)

- One sync: send the snapshot (non-hidden Categories and the Payers list), fetch pending entries, import each one not imported before, then delete the imported ones from the inbox (9, 13, 14).
- Imported entries are indistinguishable from ones logged directly, store suggestions included (11).
- An entry is never imported twice, even if a sync stops between importing and deleting; only its delete is retried (12).
- Impostazioni shows the last sync's time and result: how many imported, or the error (10).
- With the inbox not configured, the app is exactly as today: no button, no status (18).

## Notes

- Spec: "Implementation Decisions → Pi", "Worker API", "Schema", "Testing Decisions".
- Configuration is by environment variables, like `TLS_CERT_FILE` (`cmd/main.go`): Worker URL, Access client id, Access client secret. All three unset → off. Only one or two set → log an error at startup and stay off. Document them in `docs/guides/PI_DEPLOY_GUIDE.md`.
- New table `emergency_import`, exactly as in the spec's Schema section; bump `schemaVersion` in `cmd/migrate.go` and add the matching `migrateStep` case. Each entry is imported in its own transaction together with its `emergency_import` row.
- A sync is successful when the pending list was fetched; a failed delete does not make it a failure (the delete is retried next sync). `syncs_since` is 0 on the sync that imports the row and goes up by one on each later successful sync. Last sync time, result and consecutive failure count live in the `setting` table; 04 builds on them.
- Manual sync is an authenticated endpoint behind the existing password session (`requireSession`, `cmd/app.go`).
- UI: `web/src/pages/Settings.tsx`, shadcn/ui components only.
- An entry whose Category no longer exists is not imported, dropped or refiled: it stays on the Worker (story 17; its warning is 04).
- Inbox Expenses carry a payer picked from the Payers list, so `expense.validate()` (`cmd/expense.go`) applies unchanged; do not bypass it. An entry that still fails validation (e.g. a Payer renamed since) is treated like the missing-Category case: not imported, left on the Worker.

## Acceptance

- [ ] With pending Expenses and Incomes on a fake Worker, a sync creates matching records and the fake receives their UUIDs in `POST /api/delete`.
- [ ] The fake receives `PUT /api/snapshot` with the non-hidden Categories (`id`, `name`, `applies_to`) and the Payers, and the Access headers on every request.
- [ ] A sync whose delete fails still counts as successful; the next sync imports nothing new and retries the delete.
- [ ] Partial configuration logs an error and leaves the feature off.
- [ ] A failed delete followed by another sync creates no duplicate, and the delete is retried.
- [ ] An entry with a missing Category creates no record and stays in the inbox; other entries still import.
- [ ] With all three variables unset: no sync requests, no button or status in the UI.
- [ ] The sync endpoint refuses a request without a session.
- [ ] Impostazioni shows time plus imported count after success, or the error after failure.
- [ ] Go tests use an `httptest` fake Worker for the cases above; schema migration tests pass.
