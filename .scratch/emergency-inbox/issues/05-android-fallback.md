# 05: Android shell falls back to the Emergency inbox

Status: ready-for-agent
Blocked by: 01 (the code can be written earlier; manual testing needs a real Worker URL, so a deployed one: see 02)

## Behaviour

When the Android app cannot load the Pi, it shows the Emergency inbox instead of an error, with a way back to the Pi once it is reachable again. (Story 1.)

## Notes

- `android/src/app/sonicfinance/MainActivity.java`: on a main-frame load error for the Pi URL, load the Worker URL. Errors on sub-resources do not trigger it.
- The Worker URL is filled in at build time like `@SONIC_URL@`: `android/build.sh` `sed`s the placeholder from the `SONIC_URL` environment variable, so the hostname never lands in git.
- Any main-frame load error triggers the fallback, Tailscale-only failures included. Every app start tries the Pi first, so it returns by itself; the inbox page's own link reloads the Pi. A drop while the app is already open falls back only on the next start or reload (accepted). Spec: "Implementation Decisions → Android shell".
- The Access login must work inside the WebView (one-time PIN; see 02).
- `android/` is currently untracked in git.

## Acceptance

- [ ] With the Pi reachable, the app behaves as today.
- [ ] Manual: with the Pi stopped, opening the app shows the Emergency inbox.
- [ ] Manual: with the Pi started again, the shown way back returns to the app.
- [ ] The Worker URL comes from the build environment; no hostname is committed.
