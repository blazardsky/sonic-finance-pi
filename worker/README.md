# Emergency inbox Worker

A small private page, on your own Cloudflare account, that takes new Expenses and Incomes while the
app on the Pi can't be reached; the Pi pulls them in later. See
[ADR-0018](../docs/adr/0018-emergency-inbox-on-a-cloudflare-worker-the-pi-pulls-from.md) and the
[spec](../.scratch/emergency-inbox/spec.md). It is optional.

In the commands below, replace `inbox.example.com`, `you@example.com` and every `<...>`.

## Prerequisites

- A Cloudflare account with a domain (zone) on it.
- A Zero Trust organization on that account (the free plan is enough).
- Node, pnpm, and Wrangler (installed by `pnpm install` in `worker/`; log in with `npx wrangler login`).
- Optional: the `cf` CLI, which can do the Access part from the terminal. If your login sees several
  accounts, set `CLOUDFLARE_ACCOUNT_ID` for both `cf` and `wrangler`.

## 1. Order matters: Access first, deploy second

The Worker has **no authentication of its own**. Cloudflare Access is the only gate, so create the
Access application **before** the first deploy, or the inbox is publicly writable until you do.

## 2. Access

Do either the dashboard steps or the `cf` commands. Don't modify any other Access application, policy
or user you already have.

### Dashboard (under Zero Trust)

1. **Integrations → Identity providers** (in older dashboards, **Settings → Authentication**): add
   **One-time PIN**. Don't use Google: Google blocks sign-in inside Android WebViews, so the
   [Android app](../android/README.md)'s fallback would fail.
2. **Access controls → Service credentials → Service Tokens**: create one, e.g. `sonic-pi`, with a
   non-expiring duration. With a 1-year expiry, sync silently breaks a year later; the trade-off is
   that you must rotate it yourself if it leaks. The Client Secret is **shown once**. Keep it for
   step 5 and never commit it.
3. **Access controls → Applications**: create a **self-hosted** application for your inbox hostname:
   - session duration 730 hours (the maximum);
   - identity providers: only **One-time PIN**, with "instant auth" (auto redirect) on;
   - hidden from the App Launcher;
   - policy 1: action **Allow**, include the email of each household member;
   - policy 2: action **Service Auth**, include the service token.

### `cf` commands

```sh
# Find the id of the One-time PIN provider.
cf zero-trust identity-providers list
# Only if there is none:
cf zero-trust identity-providers create --body '{"name":"One-time PIN","type":"onetimepin","config":{}}'

# The output contains the secret: write it to a private file instead of the screen.
(umask 077; cf zero-trust access service-tokens create --name sonic-pi --duration forever > ~/sonic-pi-token.json)
```

`~/sonic-pi-token.json` holds the token's `id` (used below), `client_id` and `client_secret` (used on
the Pi). Delete the file once the Pi is configured.

```sh
cf zero-trust access applications create --body '{
  "type": "self_hosted",
  "name": "emergency-inbox",
  "domain": "inbox.example.com",
  "session_duration": "730h",
  "allowed_idps": ["<otp idp id>"],
  "auto_redirect_to_identity": true,
  "app_launcher_visible": false,
  "policies": [
    { "name": "household", "decision": "allow", "include": [{ "email": { "email": "you@example.com" } }] },
    { "name": "sonic-pi", "decision": "non_identity", "include": [{ "service_token": { "token_id": "<token id>" } }] }
  ]
}'
```

## 3. Deploy the Worker

All from `worker/`:

```sh
pnpm install
cp wrangler.jsonc wrangler.local.jsonc          # gitignored: your real values go here
npx wrangler d1 create emergency-inbox          # if it offers to edit a config file, say no
```

In `wrangler.local.jsonc`, paste the printed `database_id` and change the route `pattern` to your
hostname. Then:

```sh
npx wrangler d1 migrations apply DB --remote -c wrangler.local.jsonc
npx wrangler secret put PI_URL -c wrangler.local.jsonc   # if asked to create the Worker, say yes
npx wrangler deploy -c wrangler.local.jsonc              # the custom domain creates the DNS record
```

`PI_URL` is the app's address, behind the inbox's "Torna all'app (riprova il Pi)" link. It is a
secret so that your tailnet hostname stays out of git; without it the link is hidden.

Always pass `-c wrangler.local.jsonc`: the tracked `wrangler.jsonc` holds placeholders.

## 4. Verify

```sh
# No credentials: expect a 302 to <team>.cloudflareaccess.com
curl -sI https://inbox.example.com/

# Service token: expect 200 and []
read -r ID; read -rs SECRET    # paste client_id, then client_secret
curl -i -H "CF-Access-Client-Id: $ID" -H "CF-Access-Client-Secret: $SECRET" \
  https://inbox.example.com/api/pending
```

Do not enter anything real until the first check passes.

## 5. Configure the Pi

On the Pi, put the three variables in a root-only file and hand it to the service:

```sh
sudo install -d -m 700 /etc/sonic-finance
sudo install -m 600 -o root -g root /dev/null /etc/sonic-finance/inbox.env
sudoedit /etc/sonic-finance/inbox.env
```

```ini
EMERGENCY_INBOX_URL=https://inbox.example.com
EMERGENCY_INBOX_CLIENT_ID=<client_id>
EMERGENCY_INBOX_CLIENT_SECRET=<client_secret>
```

```sh
sudo install -d /etc/systemd/system/sonic-finance.service.d
printf '[Service]\nEnvironmentFile=/etc/sonic-finance/inbox.env\n' |
  sudo tee /etc/systemd/system/sonic-finance.service.d/emergency-inbox.conf
sudo systemctl daemon-reload && sudo systemctl restart sonic-finance
```

This assumes the service is called `sonic-finance`, as in
[`scripts/ci-deploy.sh`](../scripts/ci-deploy.sh). That script only replaces the binary and restarts,
so the drop-in survives automatic deploys.

Then open **Impostazioni** and press **Sincronizza ora** in the "Inbox di emergenza" card: until the
first sync the inbox has no Categories or Payers to offer.

How it behaves ([`cmd/emergency.go`](../cmd/emergency.go)):

- Set all three variables or none. With none the feature is off; with only some, the server logs an
  error at startup and leaves it off.
- It syncs 24 hours after the last attempt, and catches up at startup if that is already overdue (or
  there has never been one).
- The Dashboard warns after 3 failed syncs in a row, when an imported registrazione is still in the
  inbox at its third sync, and when one could not be imported (for example, its Category is gone).

## 6. Using it

- **Android:** the [app](../android/README.md), built with `SONIC_INBOX_URL`, shows the inbox by
  itself when it can't load the Pi.
- **Any browser:** visit `https://inbox.example.com/`, enter your email, then the code you receive.

## 7. Rotating the token, turning it off

- **Rotate** (for instance after a leak): on the Service Tokens page, rotate the secret (the old one
  stops working at once), update `/etc/sonic-finance/inbox.env`, restart the service and press
  **Sincronizza ora**.
- **Turn it off:** sync one last time so nothing is left waiting, then delete the
  `emergency-inbox.conf` drop-in and `inbox.env`, `daemon-reload` and restart.
- **Tear down:** `npx wrangler delete -c wrangler.local.jsonc`,
  `npx wrangler d1 delete emergency-inbox`, then delete the Access application and the service token.
