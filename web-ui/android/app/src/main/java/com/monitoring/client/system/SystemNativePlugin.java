package com.monitoring.client.system;

import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.net.Uri;
import android.app.Activity;

import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;

/** WebView → 系统动作桥：打开外部链接、切换状态栏/导航栏图标明暗。 */
@CapacitorPlugin(name = "SystemNative")
public class SystemNativePlugin extends Plugin {
    @PluginMethod
    public void openUrl(PluginCall call) {
        String url = call.getString("url");
        if (url == null || !(url.startsWith("http://") || url.startsWith("https://"))) {
            call.reject("仅支持 http/https 链接");
            return;
        }
        try {
            Intent intent = new Intent(Intent.ACTION_VIEW, Uri.parse(url));
            intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            getContext().startActivity(intent);
            call.resolve();
        } catch (ActivityNotFoundException e) {
            call.reject("无法打开浏览器");
        }
    }

    @PluginMethod
    public void setSystemBarsTheme(PluginCall call) {
        boolean dark = Boolean.TRUE.equals(call.getBoolean("dark", false));
        Activity activity = getActivity();
        if (activity == null) {
            call.reject("当前没有 Activity");
            return;
        }
        activity.runOnUiThread(() -> SystemBars.setDark(activity, dark));
        call.resolve();
    }
}
