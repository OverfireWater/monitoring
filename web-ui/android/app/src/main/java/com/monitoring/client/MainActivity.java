package com.monitoring.client;

import android.os.Bundle;
import android.webkit.WebView;

import androidx.core.view.ViewCompat;
import androidx.core.view.WindowInsetsCompat;

import com.getcapacitor.BridgeActivity;
import com.getcapacitor.BridgeWebViewClient;
import com.monitoring.client.live.LiveNativePlugin;
import com.monitoring.client.system.SystemBars;
import com.monitoring.client.system.SystemNativePlugin;

public class MainActivity extends BridgeActivity {
    private WindowInsetsCompat lastInsets;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        // 必须在 super.onCreate 之前注册，Capacitor 在 super.onCreate 里构建 Bridge
        registerPlugin(LiveNativePlugin.class);
        registerPlugin(SystemNativePlugin.class);
        super.onCreate(savedInstanceState);

        SystemBars.setupEdgeToEdge(this);
        SystemBars.setDark(this, false);
        WebView webView = getBridge().getWebView();
        if (webView == null) {
            return;
        }
        // 页面每次加载完成都重新写 CSS 安全区变量（页面导航会清掉内联样式）。
        getBridge().setWebViewClient(new BridgeWebViewClient(getBridge()) {
            @Override
            public void onPageFinished(WebView view, String url) {
                super.onPageFinished(view, url);
                applyWebInsets(view);
            }
        });
        ViewCompat.setOnApplyWindowInsetsListener(webView, (v, insets) -> {
            lastInsets = insets;
            SystemBars.applyInsetsToWeb(webView, insets);
            return insets;
        });
        ViewCompat.requestApplyInsets(webView);
    }

    private void applyWebInsets(WebView webView) {
        WindowInsetsCompat insets = lastInsets;
        if (insets == null) {
            insets = ViewCompat.getRootWindowInsets(webView);
        }
        SystemBars.applyInsetsToWeb(webView, insets);
    }
}
