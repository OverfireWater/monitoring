package com.monitoring.client.system;

import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.provider.Settings;
import android.util.Log;

import androidx.core.content.FileProvider;

import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.Locale;
import java.util.concurrent.atomic.AtomicBoolean;

/** WebView → 系统动作桥：打开外部链接、应用内下载并安装更新、切换状态栏/导航栏图标明暗。 */
@CapacitorPlugin(name = "SystemNative")
public class SystemNativePlugin extends Plugin {
    private static final String TAG = "SystemNative";
    private static final String UPDATE_DIR = "updates";
    private static final String PREFS = "system_native";
    private static final String KEY_PENDING_INSTALL = "pending_install";
    private static final int CONNECT_TIMEOUT_MS = 15_000;
    private static final int READ_TIMEOUT_MS = 30_000;
    /** 进度事件节流：约 8 次/秒，避免频繁跨桥。 */
    private static final long PROGRESS_INTERVAL_MS = 120L;

    private final AtomicBoolean downloading = new AtomicBoolean(false);
    /** 已下载但用户还没在系统设置里授予「安装未知应用」权限的包；返回前台时自动继续安装。 */
    private volatile File pendingInstall;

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

    /**
     * 应用内下载更新 APK：直接下载到应用 cache/updates，边下边通过 downloadProgress 事件回报进度；
     * 下载完成后校验 sha256（调用方提供时），resolve 返回本地路径。
     */
    @PluginMethod
    public void downloadUpdate(PluginCall call) {
        String url = call.getString("url");
        String fileName = call.getString("fileName");
        String sha256 = call.getString("sha256", "");
        if (url == null || !(url.startsWith("http://") || url.startsWith("https://"))) {
            call.reject("仅支持 http/https 链接");
            return;
        }
        if (fileName == null || !fileName.matches("[A-Za-z0-9._-]+")
                || !fileName.toLowerCase(Locale.US).endsWith(".apk")) {
            call.reject("安装包文件名不合法");
            return;
        }
        if (!downloading.compareAndSet(false, true)) {
            call.reject("已有更新在下载中");
            return;
        }
        final File dir = new File(getContext().getCacheDir(), UPDATE_DIR);
        if (!dir.exists() && !dir.mkdirs()) {
            downloading.set(false);
            call.reject("无法创建下载目录");
            return;
        }
        final File part = new File(dir, fileName + ".part");
        final File target = new File(dir, fileName);
        final String expectedSha = sha256 == null ? "" : sha256.trim().toLowerCase(Locale.US);

        new Thread(() -> {
            HttpURLConnection conn = null;
            try {
                URL u = new URL(url);
                conn = (HttpURLConnection) u.openConnection();
                conn.setConnectTimeout(CONNECT_TIMEOUT_MS);
                conn.setReadTimeout(READ_TIMEOUT_MS);
                conn.setInstanceFollowRedirects(true);
                conn.setRequestProperty("User-Agent", "monitoring-client");
                int code = conn.getResponseCode();
                if (code != HttpURLConnection.HTTP_OK) {
                    throw new IOException("下载失败：HTTP " + code);
                }
                long total = conn.getContentLength();
                if (total <= 0) {
                    total = -1;
                }

                MessageDigest digest = null;
                if (!expectedSha.isEmpty()) {
                    try {
                        digest = MessageDigest.getInstance("SHA-256");
                    } catch (NoSuchAlgorithmException e) {
                        throw new IOException("设备不支持 SHA-256 校验");
                    }
                }

                long downloaded = 0;
                long lastEmit = 0;
                int lastPercent = -1;
                byte[] buf = new byte[64 * 1024];
                try (InputStream in = conn.getInputStream();
                     FileOutputStream out = new FileOutputStream(part)) {
                    int n;
                    while ((n = in.read(buf)) > 0) {
                        out.write(buf, 0, n);
                        if (digest != null) {
                            digest.update(buf, 0, n);
                        }
                        downloaded += n;
                        int percent = total > 0 ? (int) Math.min(100L, downloaded * 100L / total) : -1;
                        long now = SystemClock.elapsedRealtime();
                        if (percent != lastPercent && (percent == 100 || now - lastEmit >= PROGRESS_INTERVAL_MS)) {
                            lastPercent = percent;
                            lastEmit = now;
                            emitProgress(percent, downloaded, total);
                        }
                    }
                    out.getFD().sync();
                }
                if (downloaded <= 0) {
                    throw new IOException("下载内容为空");
                }
                if (digest != null) {
                    String actual = toHex(digest.digest());
                    if (!actual.equals(expectedSha)) {
                        throw new IOException("安装包校验失败");
                    }
                }
                if (target.exists() && !target.delete()) {
                    throw new IOException("无法覆盖旧安装包");
                }
                if (!part.renameTo(target)) {
                    throw new IOException("无法保存安装包");
                }
                emitProgress(100, downloaded, total > 0 ? total : downloaded);
                JSObject result = new JSObject();
                result.put("path", target.getAbsolutePath());
                result.put("bytes", downloaded);
                mainHandler().post(() -> call.resolve(result));
            } catch (Exception e) {
                //noinspection ResultOfMethodCallIgnored
                part.delete();
                Log.w(TAG, "update download failed: " + e.getMessage());
                String msg = e.getMessage() != null ? e.getMessage() : "更新下载失败";
                mainHandler().post(() -> call.reject(msg, e));
            } finally {
                downloading.set(false);
                if (conn != null) {
                    conn.disconnect();
                }
            }
        }, "update-download").start();
    }

    /**
     * 调起系统安装器。Android 8+ 需要「安装未知应用」权限：未授权时打开系统设置并返回 needPermission，
     * 用户授予后返回本应用时由 handleOnResume 自动继续安装。
     */
    @PluginMethod
    public void installUpdate(PluginCall call) {
        String path = call.getString("path");
        if (path == null || path.isEmpty()) {
            call.reject("缺少安装包路径");
            return;
        }
        File apk;
        try {
            apk = new File(path).getCanonicalFile();
            File base = new File(getContext().getCacheDir(), UPDATE_DIR).getCanonicalFile();
            if (!apk.getPath().startsWith(base.getPath() + File.separator)) {
                call.reject("安装包路径不合法");
                return;
            }
        } catch (IOException e) {
            call.reject("安装包路径不合法");
            return;
        }
        if (!apk.isFile()) {
            call.reject("安装包不存在，请重新下载");
            return;
        }
        JSObject result = new JSObject();
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O
                && !getContext().getPackageManager().canRequestPackageInstalls()) {
            pendingInstall = apk;
            savePendingInstall(apk);
            try {
                Intent i = new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                        Uri.parse("package:" + getContext().getPackageName()));
                i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                getContext().startActivity(i);
            } catch (ActivityNotFoundException e) {
                clearPendingInstall();
                call.reject("无法打开安装权限设置");
                return;
            }
            result.put("started", false);
            result.put("needPermission", true);
            result.put("message", "请在系统设置中允许本应用安装应用，返回后自动继续");
            call.resolve(result);
            return;
        }
        clearPendingInstall();
        boolean started = launchInstaller(apk);
        result.put("started", started);
        result.put("needPermission", false);
        call.resolve(result);
    }

    @Override
    protected void handleOnResume() {
        super.handleOnResume();
        // 进程存活时用字段，进程被系统回收后从 SharedPreferences 恢复，避免用户授权返回后重新下载。
        File apk = pendingInstall;
        if (apk == null) {
            apk = loadPendingInstall();
        }
        if (apk == null) {
            return;
        }
        if (!apk.isFile()) {
            clearPendingInstall();
            return;
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O
                && !getContext().getPackageManager().canRequestPackageInstalls()) {
            return;
        }
        clearPendingInstall();
        launchInstaller(apk);
    }

    private void savePendingInstall(File apk) {
        getContext().getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                .edit().putString(KEY_PENDING_INSTALL, apk.getAbsolutePath()).apply();
    }

    private File loadPendingInstall() {
        String path = getContext().getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                .getString(KEY_PENDING_INSTALL, null);
        return path == null || path.isEmpty() ? null : new File(path);
    }

    private void clearPendingInstall() {
        pendingInstall = null;
        getContext().getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                .edit().remove(KEY_PENDING_INSTALL).apply();
    }

    private boolean launchInstaller(File apk) {
        try {
            Uri uri = FileProvider.getUriForFile(getContext(),
                    getContext().getPackageName() + ".fileprovider", apk);
            Intent intent = new Intent(Intent.ACTION_VIEW);
            intent.setDataAndType(uri, "application/vnd.android.package-archive");
            intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
            getContext().startActivity(intent);
            return true;
        } catch (Exception e) {
            Log.w(TAG, "launch installer failed: " + e.getMessage());
            return false;
        }
    }

    private void emitProgress(int percent, long downloaded, long total) {
        JSObject data = new JSObject();
        data.put("percent", percent);
        data.put("downloaded", downloaded);
        data.put("total", total);
        mainHandler().post(() -> notifyListeners("downloadProgress", data));
    }

    private static Handler mainHandler() {
        return new Handler(Looper.getMainLooper());
    }

    private static String toHex(byte[] bytes) {
        StringBuilder sb = new StringBuilder(bytes.length * 2);
        for (byte b : bytes) {
            sb.append(String.format(Locale.US, "%02x", b));
        }
        return sb.toString();
    }
}
