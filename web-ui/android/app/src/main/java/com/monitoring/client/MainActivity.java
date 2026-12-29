package com.monitoring.client;

import android.os.Bundle;

import com.getcapacitor.BridgeActivity;
import com.monitoring.client.live.LiveNativePlugin;
import com.monitoring.client.system.SystemNativePlugin;

public class MainActivity extends BridgeActivity {
    @Override
    protected void onCreate(Bundle savedInstanceState) {
        // 必须在 super.onCreate 之前注册，Capacitor 在 super.onCreate 里构建 Bridge
        registerPlugin(LiveNativePlugin.class);
        registerPlugin(SystemNativePlugin.class);
        super.onCreate(savedInstanceState);
    }
}
