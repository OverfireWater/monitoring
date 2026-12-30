package com.monitoring.client.system;

import android.app.Activity;
import android.graphics.Color;
import android.os.Build;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.webkit.WebView;

import androidx.core.graphics.Insets;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsCompat;
import androidx.core.view.WindowInsetsControllerCompat;

import java.util.Locale;

/** Edge-to-edge 与安全区：状态栏/导航栏透明、刘海与手势/三键导航 Insets 注入。 */
public final class SystemBars {
    private SystemBars() {}

    public static void setupEdgeToEdge(Activity activity) {
        Window window = activity.getWindow();
        WindowCompat.setDecorFitsSystemWindows(window, false);
        window.setStatusBarColor(Color.TRANSPARENT);
        window.setNavigationBarColor(Color.TRANSPARENT);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            window.setStatusBarContrastEnforced(false);
            window.setNavigationBarContrastEnforced(false);
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            WindowManager.LayoutParams lp = window.getAttributes();
            lp.layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES;
            window.setAttributes(lp);
        }
    }

    /** dark=true 表示深色页面，需要浅色状态栏/导航栏图标；false 为浅色页面深色图标。 */
    public static void setDark(Activity activity, boolean dark) {
        WindowInsetsControllerCompat controller =
                WindowCompat.getInsetsController(activity.getWindow(), activity.getWindow().getDecorView());
        controller.setAppearanceLightStatusBars(!dark);
        controller.setAppearanceLightNavigationBars(!dark);
    }

    /** 原生全屏页面：把系统栏/刘海高度作为根布局 padding，内容不压到导航键或挖孔。 */
    public static void applyInsetsPadding(View root) {
        ViewCompat.setOnApplyWindowInsetsListener(root, (v, insets) -> {
            Insets i = insets.getInsets(
                    WindowInsetsCompat.Type.systemBars() | WindowInsetsCompat.Type.displayCutout());
            v.setPadding(i.left, i.top, i.right, i.bottom);
            return insets;
        });
        ViewCompat.requestApplyInsets(root);
    }

    /** WebView 页面：把安全区写成 CSS 变量（--safe-top/right/bottom/left），由 styles.css 使用。 */
    public static void applyInsetsToWeb(WebView webView, WindowInsetsCompat insets) {
        if (webView == null || insets == null) {
            return;
        }
        Insets i = insets.getInsets(
                WindowInsetsCompat.Type.systemBars() | WindowInsetsCompat.Type.displayCutout());
        float density = webView.getResources().getDisplayMetrics().density;
        String js = String.format(Locale.US,
                "document.documentElement.style.setProperty('--safe-top','%.1fpx');" +
                        "document.documentElement.style.setProperty('--safe-right','%.1fpx');" +
                        "document.documentElement.style.setProperty('--safe-bottom','%.1fpx');" +
                        "document.documentElement.style.setProperty('--safe-left','%.1fpx');",
                i.top / density, i.right / density, i.bottom / density, i.left / density);
        webView.evaluateJavascript(js, null);
    }
}
