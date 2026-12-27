package app.sonicfinance;

import android.app.Activity;
import android.net.Uri;
import android.net.http.SslError;
import android.os.Bundle;
import android.webkit.CookieManager;
import android.webkit.SslErrorHandler;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;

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
                // No isForMainFrame here: only the start page counts.
                if (URL.equals(err.getUrl())) fallBack(Uri.parse(URL));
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
        if (INBOX_URL.isEmpty() || !onPi(failed)) return;
        dropHistory = true;
        web.loadUrl(INBOX_URL);
    }

    @Override
    protected void onPause() {
        super.onPause();
        CookieManager.getInstance().flush(); // the session cookie survives the app being killed
    }

    @Override
    public void onBackPressed() {
        if (web.canGoBack()) {
            web.goBack();
        } else {
            super.onBackPressed();
        }
    }
}
