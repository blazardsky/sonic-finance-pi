Status: ready-for-agent

# Emergency inbox: log Expenses and Incomes while the home connection is down

## Problem Statement

The app lives on the Pi at home and is reached over Tailscale. When the home internet connection is down, the Pi is unreachable from anywhere, so nothing can be logged until it comes back, and spending done in the meantime is either forgotten or has to be reconstructed later from memory.

## Solution

A small, private Cloudflare Worker acts as an **Emergency inbox**: a holding place that accepts new Expenses and Incomes only, while the Pi cannot be reached.

- The Worker never contacts the Pi. The **Pi pulls** from the Worker over ordinary outbound HTTPS, so the Pi stays closed to the internet exactly as today and no tunnel is needed (a Worker cannot join a tailnet).
- The Pi syncs **once a day** and **on demand** from Impostazioni. A sync imports every pending entry as a normal Expense or Income, then tells the Worker to delete what it imported.
- The Android shell falls back to the Worker's page when it cannot load the Pi.
- The Worker is protected by a **dedicated Cloudflare Access application** that covers only the Worker's hostname. Other Access applications and their users are not touched.
- Data sits on Cloudflare only between being logged and the next successful sync. Accepted as an emergency trade-off (amends ADR-0007's "everything stays in the tailnet"; record as a new ADR).

## User Stories

**Logging in an emergency**

1. As a household member whose home internet is down, I want the Android app to show the Emergency inbox instead of an error, so I can still log what I spend.
2. As a household member, I want the inbox to make it obvious that I am in emergency mode and what will happen to my entries, so I don't think they are lost or already in the main app.
3. As a household member, I want to log an Expense with date, amount, Category, payer, store and note, so the essentials are captured.
4. As a household member, I want to log an Income with amount, Category, payment date, payer and note.
5. As a household member, I want to pick Categories from the household's real list, so imported entries land where I expect.
6. As a household member, I want to see and delete the entries still waiting in the inbox, so I can fix a mistake before it is imported.
7. As a household member, I want nothing else in the inbox (no lists, totals, editing of past data), so it stays tiny and holds as little data as possible.
8. As a household member, I want to log in once via Cloudflare Access email code and stay logged in on the phone, so emergency logging is not slowed down by authentication.

**Syncing**

9. As a household member, I want the Pi to import pending entries once a day by itself, so I don't have to remember.
10. As a household member, I want a "Sincronizza ora" button in Impostazioni with the result of the last sync (when, how many imported, or the error), so I can bring entries in as soon as the connection is back.
11. As a household member, I want imported entries to appear as ordinary Expenses and Incomes, indistinguishable from ones logged directly.
12. As a household member, I want an entry never to be imported twice, even if a sync is interrupted between importing and deleting.
13. As a household member, I want the inbox emptied of what was imported after each successful sync.
14. As a household member, I want each sync to refresh the Category and Payer lists the inbox offers, so one added on the Pi shows up there.

**When something is wrong**

15. As a household member, I want a warning in the app if an imported entry is still in the inbox at its third sync (the one that imported it plus two more), so I can clean it up by hand.
16. As a household member, I want a warning in the app if 3 syncs in a row fail (Worker unreachable, rejected credentials), so a broken setup does not go unnoticed while entries pile up.
17. As a household member, I want an entry whose Category no longer exists on the Pi to be reported rather than dropped or filed somewhere arbitrary.
18. As a household with the inbox not configured, I want the app to behave exactly as today, with no sync button or warnings.

## Implementation Decisions

**Worker (new, `worker/` in this repo, with its own Wrangler config)**
- Storage: D1. Holds pending entries and the snapshot (Categories and Payers) only.
- Each entry gets a UUID generated in the Worker when it is logged.
- Serves its own minimal form page (the Pi's SPA is unavailable by definition when it is needed). Small HTML, no build step required; Italian UI strings.
- API used by the Pi: list pending entries, delete entries by UUID, replace the snapshot.
- Free plan is sufficient for this volume.

**Access**
- One new Access application scoped to the Worker's hostname only.
- Policy 1: Allow, the household's email(s), login method **one-time PIN**. Google login is blocked by Google inside Android WebViews, so it cannot be the login method.
- Policy 2: Service Auth, a service token used by the Pi.
- Existing Access applications, policies and users are not modified.

**Pi**
- Configured by environment variables, like `TLS_CERT_FILE`: Worker URL, Access client id, Access client secret. All three unset → feature off (story 18).
- Sync = push the snapshot, fetch pending, import each entry not already in `emergency_import` in one transaction per entry, then delete the imported UUIDs on the Worker.
- An entry whose UUID is already in `emergency_import` is never imported again; its delete is retried.
- Daily timer in-process. Manual sync is an authenticated endpoint behind the existing password session.
- Daily sync runs 24 h after the last attempt (not at a fixed hour: the Pi Zero's clock can be unset at boot, see `clockSane`), plus once at startup if the last attempt is older than 24 h.
- Warnings (stories 15–17) show as a banner on the Dashboard; Impostazioni shows the last sync's time and result next to "Sincronizza ora".

**Settled rules**
- A sync is successful when the Pi fetched the pending list. A failed delete does not make it a failure; the delete is retried next sync.
- An entry whose Category no longer exists is not imported and stays on the Worker. The Dashboard banner says how many entries are waiting for that reason; the fix is deleting and re-logging it from the inbox page.
- Only one or two of the three env vars set: the Pi logs an error at startup and the feature stays off.
- Access session duration: the longest Cloudflare allows.
- Before the first sync the inbox has no Categories: setup (deploy) ends with a "Sincronizza ora".

**Android shell**
- On a main-frame load error for the Pi URL, load the Worker URL instead. The Worker URL is filled in at build time the same way `SONIC_URL` is. Any main-frame load error triggers it, including a Tailscale-only failure. Every app start tries the Pi first, so it returns by itself once the Pi is reachable; the inbox page also offers a reload of the Pi. A connection that drops while the app is already open falls back only on the next start or reload (accepted).

## Worker API

All under the Worker's hostname, behind Access (the Pi sends `CF-Access-Client-Id` / `CF-Access-Client-Secret`). Money in integer cents, dates `YYYY-MM-DD`, matching the Pi.

- `GET /api/pending` → `[{uuid, kind, amount_cents, category_id, date, store, payer, note, created_at}]`. `kind` is `expense` or `income`; `date` is `occurred_on` for an Expense and `payment_date` for an Income; `store` is empty for Incomes.
- `POST /api/delete` body `{"uuids": [...]}` → `204`. Unknown UUIDs are ignored.
- `PUT /api/snapshot` body `{"categories": [{id, name, applies_to}], "payers": ["…"]}` (non-hidden Categories only; Payers as listed in Impostazioni) → `200` with `{"dropped": {"categories": [ids], "payers": ["…"]}}`. Replaces both lists. A Category name or Payer over 100 characters (characters, not UTF-16 code units) is left out and listed in `dropped`, and the rest is stored; the Pi records what was dropped, by name, as the snapshot error shown in Impostazioni. A malformed body → `400`, and the old lists stay.

The form page filters Categories by `applies_to` (`expense`/`income`/`both`). An Expense's payer is picked from the Payers list (the Pi refuses an Expense without one); an Income's payer stays free text.

## Schema

New table on the Pi. Expenses and Incomes are not altered (they have no UUID of their own today).

```sql
CREATE TABLE emergency_import (
	uuid         TEXT PRIMARY KEY,
	kind         TEXT NOT NULL CHECK (kind IN ('expense', 'income')),
	record_id    INTEGER NOT NULL,
	imported_at  TEXT NOT NULL,
	syncs_since  INTEGER NOT NULL DEFAULT 0
) STRICT
```

- `syncs_since` is 0 on the sync that imports the row; each later successful sync increments it. So a row lives through 3 syncs: counts 0, 1, 2.
- A row whose UUID the Worker no longer returns and with `syncs_since >= 2` is deleted.
- A row whose UUID the Worker still returns with `syncs_since >= 2` raises the warning of story 15.
- Last sync time, last result and consecutive failure count go in the existing `setting` table.

## Testing Decisions

- Pi: sync logic against a fake Worker (`httptest`): import, idempotent re-import after a failed delete, 3-sync warning, 3-failure warning, missing Category, feature off when unconfigured.
- Worker: Wrangler/Miniflare tests for the API and UUID assignment.
- Manual: Android shell fallback with the Pi stopped.

## Out of Scope

- Editing or viewing existing data from the Worker.
- Items, Tags, Recurring expenses, Contracts, Holdings and other fields beyond those in stories 3–4.
- The Worker pushing to the Pi, or any tunnel into the home network.
- Covering a Tailscale-only failure (home internet up, phone can't join the tailnet).
