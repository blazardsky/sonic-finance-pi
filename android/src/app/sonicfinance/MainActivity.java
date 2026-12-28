package app.sonicfinance;

import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.graphics.Color;
import android.net.Uri;
import android.net.http.SslError;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.webkit.CookieManager;
import android.webkit.SslErrorHandler;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

// The whole app: the web frontend, served over Tailscale, in a full-screen
// WebView. A WebView rather than a TWA because Chrome verifies a TWA's
// assetlinks.json through Google's servers, which cannot see the tailnet.
public class MainActivity extends Activity {
    // Filled in by build.sh from SONIC_URL, so the household's hostname never
    // lands in git.
    private static final String URL = "@SONIC_URL@";
    // The Emergency inbox, from SONIC_INBOX_URL; empty means no fallback.
    private static final String INBOX_URL = "@SONIC_INBOX_URL@";

    private WebView web;
    private boolean dropHistory;
    private boolean sslScreen; // the SSL error screen is up instead of the WebView

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        web = new WebView(this);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        // Setting a client at all keeps navigation in the app, not the browser.
        web.setWebViewClient(new WebViewClient() {
            @Override
            public void onReceivedError(WebView v, WebResourceRequest req, WebResourceError err) {
                if (req.isForMainFrame()) fallBack(req.getUrl());
            }

            @Override
            public void onReceivedHttpError(WebView v, WebResourceRequest req, WebResourceResponse res) {
                if (req.isForMainFrame() && res.getStatusCode() >= 500) fallBack(req.getUrl());
            }

            @Override
            public void onReceivedSslError(WebView v, SslErrorHandler handler, SslError err) {
                handler.cancel();
                // No isForMainFrame here: only the start page or the page being loaded counts.
                String url = err.getUrl();
                if (onPi(Uri.parse(url)) && (url.equals(URL) || url.equals(v.getUrl()))) showSslError();
            }

            @Override
            public void onPageFinished(WebView v, String url) {
                // Back must not return to the failed page, which would fall back again.
                if (dropHistory && !onPi(Uri.parse(url))) {
                    v.clearHistory();
                    dropHistory = false;
                }
            }
        });
        setContentView(web);
        if (state == null || web.restoreState(state) == null) {
            web.loadUrl(URL);
        }
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        // A restart while away from the Pi saves nothing, so it tries the Pi first.
        if (INBOX_URL.isEmpty() || web.getUrl() != null && onPi(Uri.parse(web.getUrl()))) {
            web.saveState(out);
        }
    }

    private static boolean onPi(Uri u) {
        return Uri.parse(URL).getAuthority().equals(u.getAuthority());
    }

    private void fallBack(Uri failed) {
        // The SSL screen stays until "Ricarica", whatever else the cancelled load reports.
        if (sslScreen || INBOX_URL.isEmpty() || !onPi(failed)) return;
        dropHistory = true;
        web.loadUrl(INBOX_URL);
    }

    // Native views, not a local page: no JavaScript bridge for remote content to reach.
    private void showSslError() {
        sslScreen = true;
        int pad = dp(24);
        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setGravity(Gravity.CENTER);
        box.setPadding(pad, pad, pad, pad);

        TextView text = new TextView(this);
        text.setText("Connessione sicura all'app non riuscita.\n\n"
                + "Probabilmente Tailscale è spento o disconnesso: attivalo, poi torna qui e ricarica.");
        text.setTextSize(18);
        text.setTextColor(Color.WHITE);
        text.setGravity(Gravity.CENTER);
        text.setPadding(0, 0, 0, pad);
        box.addView(text);

        addButton(box, "Apri Tailscale", v -> openTailscale());
        addButton(box, "Ricarica", v -> {
            sslScreen = false;
            setContentView(web);
            web.loadUrl(URL);
        });

        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        scroll.setBackgroundColor(0xFF121212); // dark in both system modes
        scroll.addView(box);
        setContentView(scroll);
    }

    private void addButton(LinearLayout box, String label, View.OnClickListener onClick) {
        Button b = new Button(this);
        b.setText(label);
        b.setTextSize(18);
        b.setMinHeight(dp(64));
        b.setOnClickListener(onClick);
        box.addView(b, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));
    }

    private int dp(int n) {
        return Math.round(n * getResources().getDisplayMetrics().density);
    }

    private void openTailscale() {
        String pkg = "com.tailscale.ipn"; // also listed in the manifest's <queries>
        Intent i = getPackageManager().getLaunchIntentForPackage(pkg);
        if (i == null) i = new Intent(Intent.ACTION_VIEW, Uri.parse("market://details?id=" + pkg));
        try {
            startActivity(i);
        } catch (ActivityNotFoundException e) {
            Toast.makeText(this, "Installa Tailscale dal Play Store", Toast.LENGTH_LONG).show();
        }
    }

    @Override
    protected void onPause() {
        super.onPause();
        CookieManager.getInstance().flush(); // the session cookie survives the app being killed
    }

    @Override
    public void onBackPressed() {
        if (!sslScreen && web.canGoBack()) {
            web.goBack();
        } else {
            super.onBackPressed();
        }
    }
}
