#!/bin/bash
# Builds android/build/sonic.apk straight from the SDK tools — one Activity,
# no dependencies, so no Gradle. Needs a JDK (brew install openjdk@21) and the
# Android SDK; override the paths below with env vars if yours differ.
#
#   SONIC_URL=https://<pi>.<tailnet>.ts.net/ ./android/build.sh
#
# Optional: SONIC_INBOX_URL=https://<worker-host>/ is the Emergency inbox, shown
# when the app cannot load SONIC_URL. Unset, the APK has no fallback. An SSL
# error is different: it shows a screen to open Tailscale and reload.
set -euo pipefail
cd "$(dirname "$0")"

: "${SONIC_URL:?set SONIC_URL to the address of the app, e.g. https://<pi>.<tailnet>.ts.net/}"
case "$SONIC_URL" in http://*|https://*) ;; *) echo "SONIC_URL must start with http:// or https://" >&2; exit 1 ;; esac
SONIC_INBOX_URL="${SONIC_INBOX_URL:-}"
case "$SONIC_INBOX_URL" in ""|http://*|https://*) ;; *) echo "SONIC_INBOX_URL must start with http:// or https://" >&2; exit 1 ;; esac

SDK="${ANDROID_HOME:-/Volumes/SSD/Library/Android/SDK}"
BT="$SDK/build-tools/36.0.0"
JAR="$SDK/platforms/android-35/android.jar"
export JAVA_HOME="${JAVA_HOME:-$(brew --prefix openjdk@21)}"
export PATH="$JAVA_HOME/bin:$PATH"
# ponytail: signed with the machine's debug key; a lost key only means
# uninstall-then-reinstall on the phone, so a release keystore buys nothing yet.
KEYSTORE="$HOME/.android/debug.keystore"

rm -rf build && mkdir -p build/res/mipmap-xxxhdpi build/classes build/src
cp ../web/public/icon-192.png build/res/mipmap-xxxhdpi/ic_launcher.png
sed -e "s|@SONIC_URL@|$SONIC_URL|" -e "s|@SONIC_INBOX_URL@|$SONIC_INBOX_URL|" src/app/sonicfinance/MainActivity.java > build/src/MainActivity.java

"$BT/aapt2" compile --dir build/res -o build/res.zip
"$BT/aapt2" link -I "$JAR" --manifest AndroidManifest.xml -o build/unsigned.apk build/res.zip
javac --release 11 -classpath "$JAR" -d build/classes build/src/*.java
"$BT/d8" --lib "$JAR" --min-api 24 --output build build/classes/app/sonicfinance/*.class
(cd build && zip -q unsigned.apk classes.dex)
"$BT/zipalign" -f 4 build/unsigned.apk build/aligned.apk
"$BT/apksigner" sign --ks "$KEYSTORE" --ks-pass pass:android --out build/sonic.apk build/aligned.apk

echo "built android/build/sonic.apk"
