package com.monitoring.client.live;

import android.content.Intent;

import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;

/** WebView 与原生播放页之间的桥：start / stop / ptz；不碰鉴权，did+pwd 由页面传入。 */
@CapacitorPlugin(name = "LiveNative")
public class LiveNativePlugin extends Plugin {
    private static PluginCall pendingStart;

    @PluginMethod
    public void start(PluginCall call) {
        String did = call.getString("did");
        String pwd = call.getString("pwd");
        if (did == null || did.isEmpty() || pwd == null || pwd.isEmpty()) {
            call.reject("缺少设备凭据");
            return;
        }
        String alias = call.getString("alias", "");
        String devType = call.getString("devType", "");
        boolean canPtz = Boolean.TRUE.equals(call.getBoolean("canPtz", false));
        boolean forceNoHevc = Boolean.TRUE.equals(call.getBoolean("forceNoHevc", false));
        // 测试入口（仅供测试）：JS 可传，也可用 adb shell am start --ez forceAov/forceZoomProtocol true。
        boolean forceAov = Boolean.TRUE.equals(call.getBoolean("forceAov", false));
        boolean forceZoomProtocol = Boolean.TRUE.equals(call.getBoolean("forceZoomProtocol", false));
        int channelCount = call.getInt("channelCount", 1);
        if (channelCount < 1) {
            channelCount = 1;
        }
        int deviceId = call.getInt("deviceId", 0);

        // 已有未完成的 start：结束旧播放页并以 superseded resolve 旧 Promise，避免 Promise 悬挂
        if (pendingStart != null) {
            PluginCall oldCall = pendingStart;
            pendingStart = null;
            LivePlayerActivity.finishActive();
            JSObject oldResult = new JSObject();
            oldResult.put("reason", "superseded");
            oldCall.resolve(oldResult);
        }
        pendingStart = call;

        Intent intent = new Intent(getContext(), LivePlayerActivity.class);
        intent.putExtra(LivePlayerActivity.EXTRA_DID, did);
        intent.putExtra(LivePlayerActivity.EXTRA_PWD, pwd);
        intent.putExtra(LivePlayerActivity.EXTRA_ALIAS, alias == null ? "" : alias);
        intent.putExtra(LivePlayerActivity.EXTRA_DEV_TYPE, devType == null ? "" : devType);
        intent.putExtra(LivePlayerActivity.EXTRA_CAN_PTZ, canPtz);
        intent.putExtra(LivePlayerActivity.EXTRA_FORCE_NO_HEVC, forceNoHevc);
        intent.putExtra(LivePlayerActivity.EXTRA_FORCE_AOV, forceAov);
        intent.putExtra(LivePlayerActivity.EXTRA_FORCE_ZOOM_PROTOCOL, forceZoomProtocol);
        intent.putExtra(LivePlayerActivity.EXTRA_CHANNEL_COUNT, channelCount);
        intent.putExtra(LivePlayerActivity.EXTRA_DEVICE_ID, deviceId);
        getContext().startActivity(intent);
    }

    @PluginMethod
    public void stop(PluginCall call) {
        LivePlayerActivity.finishActive();
        call.resolve();
    }

    @PluginMethod
    public void ptz(PluginCall call) {
        int action = call.getInt("action", 0);
        int speed = call.getInt("speed", 0);
        // JS 契约不变（{action, speed}）：speed 映射 p2，p1 用当前页算出的云台通道，sub 0
        int ret = LivePlayerActivity.sendPtzFromPlugin(action, speed);
        JSObject result = new JSObject();
        result.put("ok", ret >= 0);
        call.resolve(result);
    }

    /** 读取播放页缓存的首帧缩略图；没有则 dataUrl=null。 */
    @PluginMethod
    public void getThumbnail(PluginCall call) {
        int deviceId = call.getInt("deviceId", 0);
        if (deviceId <= 0) {
            call.reject("deviceId 不合法");
            return;
        }
        JSObject result = new JSObject();
        result.put("dataUrl", null);
        java.io.File file = new java.io.File(getContext().getFilesDir(), "thumbs/" + deviceId + ".jpg");
        if (file.isFile() && file.length() > 0) {
            try (java.io.FileInputStream in = new java.io.FileInputStream(file)) {
                java.io.ByteArrayOutputStream buf = new java.io.ByteArrayOutputStream();
                byte[] chunk = new byte[8192];
                int n;
                while ((n = in.read(chunk)) > 0) {
                    buf.write(chunk, 0, n);
                }
                result.put("dataUrl", "data:image/jpeg;base64,"
                        + android.util.Base64.encodeToString(buf.toByteArray(), android.util.Base64.NO_WRAP));
            } catch (java.io.IOException e) {
                call.reject("读取缩略图失败", e);
                return;
            }
        }
        call.resolve(result);
    }

    /** 播放页退出时回调：把 start 的 Promise 以 { reason } 结束。 */
    static void onClosed(String reason) {
        PluginCall call = pendingStart;
        pendingStart = null;
        if (call == null) {
            return;
        }
        JSObject result = new JSObject();
        result.put("reason", reason == null ? "" : reason);
        call.resolve(result);
    }
}
