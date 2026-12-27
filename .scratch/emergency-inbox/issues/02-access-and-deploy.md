# 02: Deploy the Emergency inbox behind its own Access application

Status: ready-for-human
Blocked by: 01

## Behaviour

The Emergency inbox is reachable over the internet only by the household and the Pi. A household member logs in once with an email code and stays logged in on the phone (story 8).

## Why a human

This changes the household's Cloudflare account, which also has other Access applications and users. **Do not modify any existing Access application, policy or user.**

## Steps

- Deploy the Worker and its D1 database from `worker/`. Wrangler is fine for this, since `worker/` has a Wrangler config.
- Create **one new** Access application scoped to the Worker's hostname only (`cf` CLI or dashboard).
  - Policy 1: Allow, the household's email(s), login method **one-time PIN** (Google login is blocked inside Android WebViews). Session duration: the longest Cloudflare allows.
  - Policy 2: Service Auth, with a **new** service token for the Pi.
- Keep the Worker URL, client id and client secret for the Pi's configuration (03). Do not commit them.
- Once the Pi is configured (03), press "Sincronizza ora" so the inbox gets its Categories and Payers before it is ever needed.
- ADR (an agent can do this part): new `docs/adr/` entry, next number after 0017, recording that emergency data transits Cloudflare between logging and the next successful sync, accepted as an emergency trade-off, amending ADR-0007.

## Notes

- **Order matters:** the Worker has no auth of its own. Create the Access application before, or immediately after, the first deploy, and before any real entry is logged.
- From `worker/`: `pnpm install`, `wrangler d1 create emergency-inbox`, put the returned id in `wrangler.jsonc` in place of the all-zero `database_id`, `wrangler d1 migrations apply DB --remote`, `wrangler secret put PI_URL` (the Pi's address, for the "Torna all'app" link; without it the link is hidden), `wrangler deploy`.
- Worker name `emergency-inbox`, D1 binding `DB`. `preview_urls` is already false. If a custom domain is used, also set `workers_dev: false`, so no second, unprotected `*.workers.dev` hostname remains; either way, Access must cover the hostname actually served.

- Spec: "Solution", "Implementation Decisions → Access".

## Acceptance

- [ ] An unauthenticated request to the Worker hostname is stopped by Access, on the page and on the API; no other hostname serves the Worker unprotected.
- [ ] A household email gets in with a one-time PIN, on the phone; reopening later does not ask again.
- [ ] A request with the service token's `CF-Access-Client-Id` / `CF-Access-Client-Secret` reaches `GET /api/pending`.
- [ ] After the first sync, the inbox page offers the household's Categories and Payers.
- [ ] Existing Access applications, policies and users are unchanged.
- [ ] The ADR exists and names ADR-0007 as amended.
