package com.monitoring.bridge;

import android.util.Log;

import com.p2p.pppp_api.PPCS_APIs;

import java.util.concurrent.atomic.AtomicBoolean;

/** 单设备会话：初始化 → ConnectByServer → 设备登录 → 起流 → 读 32B 头 + H.264。 */
final class LiveSession implements Runnable {
    private static final String TAG = "BridgeSession";
    static final class Config {
        String did;
        String pwd;
        String initKey;
        String initStr;
        int connectMode;
        int connectTimeout;
        int preDelaySec;
        int resolution;
        int userId;
    }

    private static final int HEADER_LEN = 32;
    private static final int MAX_FRAME = 4 * 1024 * 1024;

    private final Config cfg;
    private final FrameServer server;
    private final AtomicBoolean running = new AtomicBoolean(true);
    private volatile int session = -1;
    private volatile long lastKeepAliveMs = 0;
    private volatile int keepAliveSeq = 10;

    LiveSession(Config cfg, FrameServer server) {
        this.cfg = cfg;
        this.server = server;
    }

    void stop() {
        running.set(false);
        int s = session;
        if (s >= 0) {
            PPCS_APIs.PPCS_Close(s);
        }
    }

    @Override
    public void run() {
        if (cfg.preDelaySec > 0) {
            sleep(cfg.preDelaySec * 1000L);
        }
        int initRet = PPCS_APIs.PPCS_Initialize(buildInitParams());
        Log.i(TAG, "init ret=" + initRet);
        server.broadcastStatus("{\"event\":\"init\",\"ret\":" + initRet + ",\"api\":\""
                + escape(String.valueOf(PPCS_APIs.PPCS_GetAPIInformation())) + "\"}");
        if (initRet != 0) {
            return;
        }
        try {
            connectWithRetry();
            if (session < 0) {
                return;
            }
            if (!login()) {
                server.broadcastStatus("{\"event\":\"login_failed\"}");
                return;
            }
            writeCmd(Cmd.T_LIVE_START, Cmd.liveStart(cfg.resolution, 0, 0, padPwd()), true);
            server.broadcastStatus("{\"event\":\"live_started\"}");
            startCmdReader();
            readLoop();
        } finally {
            int s = session;
            if (s >= 0) {
                PPCS_APIs.PPCS_Close(s);
                session = -1;
            }
        }
    }

    private byte[] buildInitParams() {
        String src = cfg.initStr != null ? cfg.initStr : cfg.initKey;
        byte[] key = src.getBytes();
        byte[] out = new byte[key.length + 1];
        System.arraycopy(key, 0, out, 0, key.length);
        return out;
    }

    private void connectWithRetry() {
        int tries = 0;
        while (running.get() && session < 0 && tries < 4) {
            tries++;
            Log.i(TAG, "connect call try=" + tries + " did_len=" + cfg.did.length() + " mode=" + cfg.connectMode);
            int s = PPCS_APIs.PPCS_ConnectByServer(cfg.did, (byte) cfg.connectMode, cfg.connectTimeout, cfg.initKey);
            Log.i(TAG, "connect try=" + tries + " ret=" + s);
            server.broadcastStatus("{\"event\":\"connect\",\"ret\":" + s + ",\"try\":" + tries + "}");
            if (s >= 0) {
                session = s;
            } else {
                sleep(600);
            }
        }
    }

    private byte[] padPwd() {
        byte[] raw = cfg.pwd.getBytes();
        byte[] out = new byte[64];
        System.arraycopy(raw, 0, out, 0, Math.min(raw.length, 64));
        return out;
    }

    private boolean login() {
        byte[] payload = Cmd.login(cfg.pwd.getBytes(), false, cfg.userId);
        writeCmd(Cmd.T_DEV_LOGIN, payload, true);
        byte[] buf = new byte[512];
        int got = 0;
        long deadline = System.currentTimeMillis() + 6000;
        while (System.currentTimeMillis() < deadline) {
            int[] len = {buf.length - got};
            int ret = PPCS_APIs.PPCS_Read(session, Cmd.CH_CMD, buf, len, 800);
            if (len[0] > 0) {
                got += len[0];
                int r = parseLoginAck(buf, got);
                if (r >= 0) {
                    Log.i(TAG, "login ack got=" + got + " ret=" + ret + " result=" + r);
                    return r == 0;
                }
            }
            if (ret != 0 && ret != -3) {
                Log.i(TAG, "login read ret=" + ret + " got=" + got);
                break;
            }
        }
        Log.i(TAG, "login ack timeout got=" + got);
        return false;
    }

    /** 在累积缓冲里找 IOCTRL_DEV_LOGIN 应答：24B 头 + 12B 载荷，载荷[4] 为结果码。找不到返回 -1。 */
    private static int parseLoginAck(byte[] b, int len) {
        for (int i = 0; i + 24 + 12 <= len; i++) {
            if (readIntLE(b, i) != Cmd.DATA_HAND) {
                continue;
            }
            int cmdType = readIntLE(b, i + 8);
            int plen = readIntLE(b, i + 4);
            if (cmdType == Cmd.T_DEV_LOGIN && plen >= 12) {
                return b[i + 24 + 4] & 0xFF;
            }
        }
        return -1;
    }

    void writeCmd(int type, byte[] payload, boolean log) {
        int s = session;
        if (s < 0) {
            return;
        }
        byte[] buf = Cmd.frame(type, payload);
        int r = PPCS_APIs.PPCS_Write(s, Cmd.CH_CMD, buf, buf.length);
        if (log) {
            server.broadcastStatus("{\"event\":\"cmd_sent\",\"type\":" + type + ",\"ret\":" + r + "}");
        }
    }

    private volatile boolean cmdLoopRunning = false;
    private volatile boolean pbRunning = false;

    /** 登录后开一个命令应答读取线程：把设备回的 cmd 应答按 hex 上报给 TCP 客户端。 */
    void startCmdReader() {
        if (cmdLoopRunning) {
            return;
        }
        cmdLoopRunning = true;
        Thread t = new Thread(this::cmdLoop, "ppcs-cmd");
        t.setDaemon(true);
        t.start();
    }

    private void cmdLoop() {
        byte[] buf = new byte[8192];
        while (running.get() && cmdLoopRunning) {
            int[] len = {buf.length};
            int ret = PPCS_APIs.PPCS_Read(session, Cmd.CH_CMD, buf, len, 1000);
            if (len[0] >= 24 && readIntLE(buf, 0) == Cmd.DATA_HAND) {
                int plen = readIntLE(buf, 4);
                int type = readIntLE(buf, 8);
                int n = Math.min(plen, len[0] - 24);
                String hex = toHex(buf, 24, n);
                server.broadcastStatus("{\"event\":\"cmd\",\"type\":" + type + ",\"len\":" + plen
                        + ",\"hex\":\"" + hex + "\"}");
            } else if (ret != 0 && ret != -3) {
                server.broadcastStatus("{\"event\":\"cmd_read_ret\",\"ret\":" + ret + "}");
            }
        }
    }

    /** LISTEVENT_REQ(792)：查某时间段的录像片段。 */
    void listEvents(int channel, long fromSec, long toSec) {
        writeCmd(792, Cmd.listEvents(channel, fromSec, toSec), true);
    }

    /** RECORD_PLAYCONTROL(794)：cmd 16=起播、1=停、0=暂停、17=倍速、6=定位。同时开回放通道读帧。 */
    void startPlayback(int cmd, int param, long atSec) {
        writeCmd(794, Cmd.playControl(cmd, 16, param, atSec, cfg.userId), true);
        if (!pbRunning) {
            pbRunning = true;
            Thread t = new Thread(this::pbLoop, "ppcs-pb");
            t.setDaemon(true);
            t.start();
        }
    }

    void stopPlayback() {
        writeCmd(794, Cmd.playControl(1, 16, 0, System.currentTimeMillis() / 1000, cfg.userId), false);
        pbRunning = false;
    }

    /** 回放通道 CH=3：16B 头（flag/len/pts/type），type=16384 时再读 16B 扩展头。 */
    private void pbLoop() {
        byte[] head = new byte[16];
        int got = 0;
        byte[] body = null;
        int bodyGot = 0;
        while (running.get() && pbRunning) {
            if (got < 16) {
                int[] len = {16 - got};
                int ret = PPCS_APIs.PPCS_Read(session, (byte) 3, head, len, 1000);
                if (ret != 0 || len[0] <= 0) {
                    continue;
                }
                got += len[0];
                if (got < 16) {
                    continue;
                }
                if (readIntLE(head, 12) == 16384) { // STRUCT_EXT：再读一个 16B 头
                    got = 0;
                    int[] l2 = {16};
                    if (PPCS_APIs.PPCS_Read(session, (byte) 3, head, l2, 1000) != 0) {
                        continue;
                    }
                }
                int flen = readIntLE(head, 4);
                if (flen <= 0 || flen > 4 * 1024 * 1024) {
                    got = 0;
                    continue;
                }
                body = new byte[flen];
                bodyGot = 0;
                continue;
            }
            int[] len = {body.length - bodyGot};
            int ret = PPCS_APIs.PPCS_Read(session, (byte) 3, body, len, 1000);
            if (ret != 0 || len[0] <= 0) {
                continue;
            }
            bodyGot += len[0];
            if (bodyGot < body.length) {
                continue;
            }
            server.sendPlayback(body, 0, body.length, readIntLE(head, 8) & 0xFFFFFFFFL);
            got = 0;
            body = null;
            bodyGot = 0;
        }
    }

    private static String toHex(byte[] b, int off, int len) {
        StringBuilder sb = new StringBuilder(len * 2);
        for (int i = 0; i < len; i++) {
            sb.append(String.format("%02x", b[off + i]));
        }
        return sb.toString();
    }

    /** 重起取流：停流再起流，逼设备立刻发一个新的 IDR（新观众首帧不必等 GOP）。 */
    void restartLive() {
        writeCmd(Cmd.T_LIVE_STOP, new byte[] {0, 0, 0, 0}, false);
        sleep(250);
        writeCmd(Cmd.T_LIVE_START, Cmd.liveStart(cfg.resolution, 0, 0, padPwd()), true);
    }

    int sendPtz(int action, int p1, int p2, int p3) {
        int s = session;
        if (s < 0) {
            return -1;
        }
        byte[] buf = Cmd.frame(Cmd.T_PTZ, Cmd.ptz(action, p1, p2, p3));
        return PPCS_APIs.PPCS_Write(s, Cmd.CH_CMD, buf, buf.length);
    }

    private void readLoop() {
        byte[] header = new byte[HEADER_LEN];
        int headerGot = 0;
        byte[] body = null;
        int bodyGot = 0;
        long frames = 0;

        while (running.get()) {
            if (headerGot < HEADER_LEN) {
                int[] len = {HEADER_LEN - headerGot};
                int ret = PPCS_APIs.PPCS_Read(session, Cmd.CH_LIVE, header, len, 2000);
                if (ret != 0 || len[0] <= 0) {
                    if (ret != -3) {
                        reportRead(ret);
                    }
                    maybeKeepAlive();
                    continue;
                }
                headerGot += len[0];
                if (headerGot < HEADER_LEN) {
                    continue;
                }
                int frameLen = readIntLE(header, 4);
                if (frameLen <= 0 || frameLen > MAX_FRAME) {
                    headerGot = 0;
                    continue;
                }
                body = new byte[frameLen];
                bodyGot = 0;
                continue;
            }

            int[] len = {body.length - bodyGot};
            int ret = PPCS_APIs.PPCS_Read(session, Cmd.CH_LIVE, body, len, 2000);
            if (ret != 0 || len[0] <= 0) {
                if (ret != -3) {
                    reportRead(ret);
                }
                maybeKeepAlive();
                continue;
            }
            bodyGot += len[0];
            if (bodyGot < body.length) {
                continue;
            }
            long pts = readIntLE(header, 8) & 0xFFFFFFFFL;
            server.sendVideo(body, 0, body.length, pts);
            frames++;
            if (frames == 1 || frames % 100 == 0) {
                server.broadcastStatus("{\"event\":\"frames\",\"count\":" + frames + ",\"clients\":" + server.clientCount() + "}");
            }
            headerGot = 0;
            body = null;
            bodyGot = 0;
            maybeKeepAlive();
        }
    }

    private void reportRead(int ret) {
        server.broadcastStatus("{\"event\":\"read_ret\",\"ret\":" + ret + "}");
    }

    private void maybeKeepAlive() {
        long now = System.currentTimeMillis();
        if (now - lastKeepAliveMs > 5000) {
            lastKeepAliveMs = now;
            writeCmd(Cmd.T_KEEP_ALIVE, Cmd.keepAlive(keepAliveSeq++), false);
        }
    }

    private static int readIntLE(byte[] b, int off) {
        return (b[off] & 0xFF) | ((b[off + 1] & 0xFF) << 8) | ((b[off + 2] & 0xFF) << 16) | ((b[off + 3] & 0xFF) << 24);
    }

    private static String escape(String s) {
        return s == null ? "" : s.replace("\\", "\\\\").replace("\"", "\\\"");
    }

    private static void sleep(long ms) {
        try {
            Thread.sleep(ms);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
    }
}
