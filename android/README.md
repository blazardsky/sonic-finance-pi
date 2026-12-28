# Android app

One Activity holding a full-screen WebView that shows the app served by your Pi over Tailscale. Built
straight from the SDK tools: no dependencies, so no Gradle. A WebView rather than a Trusted Web
Activity because Chrome verifies a TWA's `assetlinks.json` through Google's servers, which cannot see
the tailnet.

## Prerequisites

- A JDK (`brew install openjdk@21`). Elsewhere than Homebrew, set `JAVA_HOME`.
- The Android SDK with `platforms;android-35` and `build-tools;36.0.0`. Set `ANDROID_HOME` to it: the
  default in [`build.sh`](build.sh) is one machine's path. `zip` must be installed too.
- A debug keystore at `~/.android/debug.keystore`. Android Studio creates it; otherwise:

  ```sh
  mkdir -p ~/.android && keytool -genkeypair -keystore ~/.android/debug.keystore \
    -storepass android -keypass android -alias androiddebugkey \
    -keyalg RSA -validity 10000 -dname "CN=Android Debug,O=Android,C=US"
  ```

## Build and install

```sh
SONIC_URL=https://<pi>.<tailnet>.ts.net/ \
SONIC_INBOX_URL=https://inbox.example.com/ \
./android/build.sh
```

`SONIC_URL` is required; `SONIC_INBOX_URL` (the [Emergency inbox](../worker/README.md)) is optional.
Both are baked into the APK, so neither hostname lands in git; rebuild to change them.

- Include the port if it isn't 443. The server's own TLS listens on `:8443`.
- Use HTTPS with a **publicly trusted certificate**. Android blocks plain HTTP by default, and apps
  don't trust user-installed CAs, so the `mkcert` setup in the
  [Pi deploy guide](../docs/guides/PI_DEPLOY_GUIDE.md#tls-certificate), which works in a browser, is
  not enough for this app.

Install with `adb install -r android/build/sonic.apk`, or send the file to the phone and open it. It
is signed with the debug keystore, so a new build from the same machine updates in place; from
another machine, uninstall first.

## Behaviour

- If the page itself (not an image or an API call) fails with a network error, or the Pi's host
  answers 5xx, the app loads the Emergency inbox, when `SONIC_INBOX_URL` was set. Every fresh start
  tries the Pi first.
- On an SSL error from the Pi it shows a native screen instead, with **Apri Tailscale** (opens the
  Tailscale app, or its Play Store page) and **Ricarica**. Only relevant when `SONIC_URL` is HTTPS.
