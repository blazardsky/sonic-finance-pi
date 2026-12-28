# The Emergency inbox is a Cloudflare Worker the Pi pulls from

When the home internet connection is down, the Pi is unreachable from anywhere (ADR-0007), so nothing can be logged until it comes back. The Emergency inbox is a small, private Cloudflare Worker, with its own D1 database, that accepts new Expenses and Incomes only while that lasts. Each entry waits there until the Pi's next successful sync imports it as an ordinary Expense or Income and tells the Worker to delete it. The Pi syncs once a day and from "Sincronizza ora" in Impostazioni, and the Android shell falls back to the Worker's page when it cannot load the Pi.

This amends ADR-0007's "everything stays in the tailnet": between being logged and the next successful sync, an emergency entry — date, amount, Category, Payer, Store and note — sits on Cloudflare, along with the household's Category and Payer lists the form offers. That is accepted as an emergency trade-off. The inbox holds nothing else: no history, no totals, nothing to view or edit beyond what is still waiting.

The Pi pulls; the Worker never reaches into the tailnet. The Pi calls the Worker over ordinary outbound HTTPS, so it stays closed to the internet exactly as before and no tunnel is needed — a Worker cannot join the tailnet anyway. The Worker sits behind a dedicated Cloudflare Access application covering only its hostname: household emails log in with a one-time PIN, and the Pi uses a service token. No other Access application, policy or user is touched.

## Considered Options

A tunnel (Cloudflare Tunnel, or exposing the Pi) so the phone reaches the Pi itself was rejected: when the home connection is down there is nothing for a tunnel to reach, and when it is up it would put the app on the public internet, which ADR-0007 says invalidates its whole security model. Having the Worker push to the Pi was rejected for the same reason as the tunnel: it needs a way into the home network.

## Consequences

Emergency data leaves the tailnet for as long as it waits, and a sync that fails keeps it there longer; the Dashboard warns after three failed syncs in a row. An entry the Worker still returns at its third sync after import is a warning too, since it is already in the app and must be removed from the inbox by hand. Turning the feature off is leaving its three environment variables unset: the app then behaves exactly as before.
