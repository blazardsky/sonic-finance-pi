# 04: Daily sync and warnings

Status: ready-for-agent
Blocked by: 03

## Behaviour

The Pi syncs by itself once a day, and the Dashboard says so when something needs a human. (Stories 9, 15, 16, 17.)

- A sync runs 24 h after the last attempt, plus once at startup if the last attempt is older than 24 h (9). Not at a fixed hour: the Pi Zero's clock can be unset at boot (see `clockSane`, `cmd/recurring.go`).
- Dashboard banner when an imported entry is still in the inbox at its third sync (counts 0, 1, 2), so it can be removed by hand (15).
- Dashboard banner when 3 syncs in a row have failed: Worker unreachable, rejected credentials (16).
- An entry whose Category no longer exists on the Pi is reported in a banner, never dropped or filed elsewhere (17).
- With the inbox not configured: no timer, no banners (18).

## Notes

- Spec: "Implementation Decisions → Pi", "Schema", "Testing Decisions".
- `emergency_import` rules: a row whose UUID the Worker no longer returns and with `syncs_since >= 2` is deleted; one the Worker still returns with `syncs_since >= 2` raises the story 15 warning.
- Banner on `web/src/pages/Dashboard.tsx`, shadcn/ui components only.

## Acceptance

- [ ] The timer fires 24 h after the last attempt; a manual sync counts as an attempt.
- [ ] At startup a sync runs only if the last attempt is older than 24 h.
- [ ] An entry still returned after 3 successful syncs shows the story 15 warning.
- [ ] 3 consecutive failures show the story 16 warning; a success resets the count.
- [ ] A missing-Category entry is reported on the Dashboard and stays in the inbox.
- [ ] Old `emergency_import` rows are pruned only under the rule above.
- [ ] Unconfigured: no sync runs and no banner appears.
- [ ] Go tests with the `httptest` fake Worker cover the 3-sync warning, 3-failure warning, missing Category, pruning and feature off.
