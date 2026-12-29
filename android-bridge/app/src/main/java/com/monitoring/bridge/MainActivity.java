package com.monitoring.bridge;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

/** 最小控制页：显示桥接状态；配置由宿主通过 adb/后端注入（SharedPreferences）。 */
public class MainActivity extends Activity {
    private TextView status;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        int pad = (int) (16 * getResources().getDisplayMetrics().density);
        root.setPadding(pad, pad, pad, pad);

        status = new TextView(this);
        status.setText("Monitoring Bridge\n\n配置键：did / pwd / initKey / mode / resolution / userId / port\n启动：adb shell am start-foreground-service -n com.monitoring.bridge/.BridgeService --es did ... --es pwd ... --es initKey ...");
        root.addView(status);

        Button start = new Button(this);
        start.setText("按已保存配置启动");
        start.setOnClickListener(v -> startService(new Intent(this, BridgeService.class)));
        root.addView(start);

        Button stop = new Button(this);
        stop.setText("停止");
        stop.setOnClickListener(v -> stopService(new Intent(this, BridgeService.class)));
        root.addView(stop);

        setContentView(root);
    }
}
