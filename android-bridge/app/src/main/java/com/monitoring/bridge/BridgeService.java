package com.monitoring.bridge;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.Service;
import android.content.Intent;
import android.os.Build;
import android.os.IBinder;

import org.json.JSONObject;

/** 常驻桥：TCP 帧服务器 + PPCS 会话。配置全部由启动 Intent（或 SharedPreferences）给出。 */
public class BridgeService extends Service implements FrameServer.CommandSink {
    static final String CHANNEL_ID = "bridge";
    static final int NOTIFICATION_ID = 41;
    static final int DEFAULT_PORT = 8081;

    private FrameServer server;
    private LiveSession session;

    @Override
    public void onCreate() {
        super.onCreate();
        startForeground(NOTIFICATION_ID, buildNotification("桥接启动中"));
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        LiveSession.Config cfg = readConfig(intent);
        if (cfg.did == null || cfg.did.isEmpty() || cfg.pwd == null || cfg.initKey == null) {
            updateNotification("缺少配置（did/pwd/initKey）");
            return START_NOT_STICKY;
        }
        stopWorkers();
        int port = intent != null && intent.hasExtra("port") ? intent.getIntExtra("port", DEFAULT_PORT) : DEFAULT_PORT;
        server = new FrameServer(port, this);
        session = new LiveSession(cfg, server);
        try {
            server.start();
        } catch (Exception e) {
            updateNotification("端口占用: " + e.getMessage());
            return START_NOT_STICKY;
        }
        updateNotification("桥接运行中 · " + cfg.did + " · 端口 " + port);
        Thread t = new Thread(session, "ppcs-session");
        t.start();
        return START_STICKY;
    }

    private LiveSession.Config readConfig(Intent intent) {
        LiveSession.Config c = new LiveSession.Config();
        c.did = pick(intent, "did");
        c.pwd = pick(intent, "pwd");
        c.initKey = pick(intent, "initKey");
        c.initStr = pick(intent, "inits");
        c.connectMode = pickInt(intent, "mode", 1);
        c.connectTimeout = pickInt(intent, "udpPort", 0);
        c.preDelaySec = pickInt(intent, "preDelay", 0);
        c.resolution = pickInt(intent, "resolution", 2);
        c.userId = pickInt(intent, "userId", 0);
        return c;
    }

    private String pick(Intent intent, String key) {
        if (intent != null && intent.hasExtra(key)) {
            String v = intent.getStringExtra(key);
            getSharedPreferences("bridge", MODE_PRIVATE).edit().putString(key, v).apply();
            return v;
        }
        return getSharedPreferences("bridge", MODE_PRIVATE).getString(key, null);
    }

    /** 数值项：宿主用 --ei 传（int extra），也兼容字符串形式。 */
    private int pickInt(Intent intent, String key, int def) {
        if (intent != null && intent.hasExtra(key)) {
            int v = intent.getIntExtra(key, def);
            getSharedPreferences("bridge", MODE_PRIVATE).edit().putInt(key, v).apply();
            return v;
        }
        return getSharedPreferences("bridge", MODE_PRIVATE).getInt(key, def);
    }

    @Override
    public void onCommand(String json) {
        try {
            JSONObject o = new JSONObject(json);
            String op = o.optString("op");
            if ("ptz".equals(op) && session != null) {
                int ret = session.sendPtz(o.optInt("action"), o.optInt("p1"), o.optInt("p2"), o.optInt("p3"));
                if (server != null) {
                    server.broadcastStatus("{\"event\":\"ptz\",\"ret\":" + ret + "}");
                }
            } else if ("restart".equals(op) && session != null) {
                session.restartLive();
                if (server != null) {
                    server.broadcastStatus("{\"event\":\"live_restarted\"}");
                }
            } else if ("list".equals(op) && session != null) {
                session.listEvents(o.optInt("channel"), o.optLong("from"), o.optLong("to"));
            } else if ("pstart".equals(op) && session != null) {
                session.startPlayback(o.optInt("cmd", 16), o.optInt("param"), o.optLong("at"));
            } else if ("pstop".equals(op) && session != null) {
                session.stopPlayback();
            } else if ("stop".equals(op)) {
                stopWorkers();
                stopSelf();
            } else if ("ping".equals(op) && server != null) {
                server.broadcastStatus("{\"event\":\"pong\",\"clients\":" + server.clientCount() + "}");
            }
        } catch (Exception e) {
            if (server != null) {
                server.broadcastStatus("{\"event\":\"bad_command\"}");
            }
        }
    }

    private void stopWorkers() {
        if (session != null) {
            session.stop();
            session = null;
        }
        if (server != null) {
            server.stop();
            server = null;
        }
    }

    private Notification buildNotification(String text) {
        NotificationManager nm = getSystemService(NotificationManager.class);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            nm.createNotificationChannel(new NotificationChannel(CHANNEL_ID, "Bridge", NotificationManager.IMPORTANCE_LOW));
        }
        return new Notification.Builder(this, CHANNEL_ID)
                .setContentTitle("Monitoring Bridge")
                .setContentText(text)
                .setSmallIcon(android.R.drawable.stat_sys_upload)
                .build();
    }

    private void updateNotification(String text) {
        getSystemService(NotificationManager.class).notify(NOTIFICATION_ID, buildNotification(text));
    }

    @Override
    public void onDestroy() {
        stopWorkers();
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
