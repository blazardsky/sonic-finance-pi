package app.sonicfinance;

import android.app.Activity;
import android.os.Bundle;
import android.webkit.CookieManager;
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

    private WebView web;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        web = new WebView(this);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        web.setWebViewClient(new WebViewClient()); // keep navigation in the app, not the browser
        setContentView(web);
        if (state == null) {
            web.loadUrl(URL);
        } else {
            web.restoreState(state);
        }
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        web.saveState(out);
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
