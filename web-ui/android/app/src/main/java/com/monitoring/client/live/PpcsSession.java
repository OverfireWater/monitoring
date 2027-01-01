package com.monitoring.client.live;

import android.util.Log;

import com.p2p.pppp_api.PPCS_APIs;

import java.nio.charset.StandardCharsets;
import java.util.Locale;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * 单设备 PPCS 会话：初始化 → ConnectByServer → 设备登录 → 起流 → 读 32B 头 + HEVC 帧。
 * 只保留实时预览需要的路径（没有帧服务器、命令应答读取与回放）。
 */
final class PpcsSession implements Runnable {
    private static final String TAG = "LiveNative";
    private static final int HEADER_LEN = 32;
    private static final int MAX_FRAME = 4 * 1024 * 1024;
    private static final int CONNECT_TRIES = 4;
    private static final long CONNECT_RETRY_MS = 600;
    /** 多镜头副摄码流的 PPCS 读通道（原版 Connect.readLiveData 对 FakeThree 起 CH2 + CH5 两路）。 */
    private static final byte CH_LIVE_SUB = 5;
    private static final byte CH_LIVE_SUB2 = 6;
    /** 对讲上行通道（原版 TalkChannel CH=1）。 */
    private static final byte CH_TALK = 1;

    // 状态码：LivePlayerActivity 按这些状态更新提示文案。
    static final int STATE_CONNECTING = 0;
    static final int STATE_CONNECTED = 1;
    static final int STATE_LOGGED_IN = 2;
    static final int STATE_STREAMING = 3;
    static final int STATE_ERROR = 4;
    static final int STATE_CLOSED = 5;

    static final class Config {
        String did;
        String pwd;
        String initStr;
        String initKey;
        int mode = 94;
        int resolution = 2;
        int userId = 0;
        /** 多镜头通道：0 为主摄，1.. 副摄；liveStart 第三参。 */
        int channel = 0;
        /** 镜头路数（后端 channel_count）：>1 时同时读 CH5（副摄）等读通道。 */
        int channelCount = 1;
    }

    interface Listener {
        void onState(int state, String detail);

        /**
         * 一帧 HEVC：ch 为 PPCS 读通道（2 主 / 5、6 副），sub 为 32B 头第 29 字节（原版 LiveAVFrame.sub）。
         */
        void onFrame(int ch, byte[] data, long pts, int sub);

        /**
         * 一帧音频：VFrameType==0（P2PKIT_VFRAME_OTHER）的帧即设备音频；
         * codecId 取 32B 头 @24（AVCodecID，81 G711U / 82 G711A / 80 AAC / 84 PCM）。
         */
        void onAudio(int ch, byte[] data, int codecId, long pts);

        /** 命令通道应答：cmdType 为 PPCS IOTYPE 码，payload 为 24B 头之后的原始载荷。 */
        void onCmd(int cmdType, byte[] payload);
    }

    private final Config cfg;
    private final Listener listener;
    private final AtomicBoolean running = new AtomicBoolean(false);
    private volatile int session = -1;
    private volatile boolean errorReported = false;
    private volatile int lastConnectRet = 0;
    private volatile long lastKeepAliveMs = 0;
    private volatile int keepAliveSeq = 10;
    /** 本会话是否成功 PPCS_Initialize：run() 的 finally 只在为 true 时配对 DeInitialize。 */
    private boolean initialized = false;

    /** PPCS 初始化是进程级全局状态：一次 Initialize 必须配对一次 DeInitialize，跨会话串行。 */
    private static final Object SDK_LOCK = new Object();
    private static boolean sdkInitialized = false;

    PpcsSession(Config cfg, Listener listener) {
        this.cfg = cfg;
        this.listener = listener;
    }

    void start() {
        if (!running.compareAndSet(false, true)) {
            return;
        }
        Thread worker = new Thread(this, "ppcs-session");
        worker.setDaemon(true);
        worker.start();
    }

    void stop() {
        running.set(false);
        closeSession();
    }

    private void closeSession() {
        int s = session;
        if (s >= 0) {
            session = -1;
            PPCS_APIs.PPCS_Close(s);
        }
    }

    @Override
    public void run() {
        try {
            listener.onState(STATE_CONNECTING, "connecting");
            if (cfg == null || cfg.did == null || cfg.did.isEmpty() || cfg.pwd == null || cfg.initKey == null) {
                fail("缺少连接参数");
                return;
            }
            // 等上一个会话完成 DeInitialize，再初始化（同一进程内 PPCS 只允许一个会话）。
            synchronized (SDK_LOCK) {
                long deadline = System.currentTimeMillis() + 5000;
                while (sdkInitialized && System.currentTimeMillis() < deadline) {
                    try {
                        SDK_LOCK.wait(200);
                    } catch (InterruptedException e) {
                        Thread.currentThread().interrupt();
                        break;
                    }
                }
                if (sdkInitialized) {
                    fail("上一个实时会话尚未释放 PPCS");
                    return;
                }
                int initRet = PPCS_APIs.PPCS_Initialize(buildInitParams());
                Log.i(TAG, "init ret=" + initRet);
                if (initRet != 0) {
                    fail("初始化失败（返回码 " + initRet + "）");
                    return;
                }
                initialized = true;
                sdkInitialized = true;
            }
            if (!connectWithRetry()) {
                if (running.get()) {
                    fail("连接设备失败（返回码 " + lastConnectRet + "，已重试 " + CONNECT_TRIES + " 次）");
                }
                return;
            }
            listener.onState(STATE_CONNECTED, "connected");
            if (!login()) {
                return;
            }
            listener.onState(STATE_LOGGED_IN, "logged_in");
            // 工作模式查询：RESP(1537) 的 aovFrameSeconds 判 AOV（原版 Connect.java:600-610 自动查询）。
            writeCmd(Cmd.T_WORK_MODE_REQ, Cmd.workMode(), true);
            // 云台通道查询：RESP(4113) 给 ptzChn（原版 LiveViewModel.getPtzInfo 登录后请求）。
            writeCmd(Cmd.T_GET_PTZ_INFO_REQ, Cmd.ptzInfoGet(), true);
            // 命令应答（变焦/校准/起流 ack）走 CH_CMD，与 CH_LIVE 读帧分线程并行。
            Thread cmdReader = new Thread(this::cmdLoop, "ppcs-cmd");
            cmdReader.setDaemon(true);
            cmdReader.start();
            int wr = writeCmd(Cmd.T_LIVE_START, Cmd.liveStart(cfg.resolution, 0, cfg.channel, padPwd()), true);
            if (wr < 0) {
                fail("发送起流命令失败（返回码 " + wr + "）");
                return;
            }
            listener.onState(STATE_STREAMING, "streaming");
            if (cfg.channelCount > 1) {
                startSubReader(CH_LIVE_SUB);
                if (cfg.channelCount > 2) {
                    startSubReader(CH_LIVE_SUB2);
                }
            }
            readLoop(Cmd.CH_LIVE);
        } finally {
            closeSession();
            if (initialized) {
                initialized = false;
                int deinitRet;
                synchronized (SDK_LOCK) {
                    deinitRet = PPCS_APIs.PPCS_DeInitialize();
                    sdkInitialized = false;
                    SDK_LOCK.notifyAll();
                }
                Log.i(TAG, "deinit ret=" + deinitRet);
            }
            if (!errorReported) {
                listener.onState(STATE_CLOSED, "closed");
            }
        }
    }

    /** PPCS_Initialize 的入参：初始化串 + 结尾 0 字节。 */
    private byte[] buildInitParams() {
        String src = (cfg.initStr != null && !cfg.initStr.isEmpty()) ? cfg.initStr : cfg.initKey;
        byte[] key = src.getBytes(StandardCharsets.UTF_8);
        byte[] out = new byte[key.length + 1];
        System.arraycopy(key, 0, out, 0, key.length);
        return out;
    }

    /** 连接（最多 4 次，间隔 600ms）；返回 ≥0 的会话句柄。 */
    private boolean connectWithRetry() {
        for (int tries = 1; tries <= CONNECT_TRIES; tries++) {
            if (!running.get()) {
                return false;
            }
            Log.i(TAG, "connect try=" + tries + " did_len=" + cfg.did.length() + " mode=" + cfg.mode);
            int s = PPCS_APIs.PPCS_ConnectByServer(cfg.did, (byte) cfg.mode, 0, cfg.initKey);
            lastConnectRet = s;
            if (s >= 0) {
                if (!running.get()) {
                    PPCS_APIs.PPCS_Close(s);
                    return false;
                }
                session = s;
                Log.i(TAG, "connect ok try=" + tries);
                return true;
            }
            Log.w(TAG, "connect try=" + tries + " ret=" + s);
            if (tries < CONNECT_TRIES) {
                sleep(CONNECT_RETRY_MS);
            }
        }
        return false;
    }

    /** 起流命令里的 64B 密码，不足补零。 */
    private byte[] padPwd() {
        byte[] raw = cfg.pwd.getBytes(StandardCharsets.UTF_8);
        byte[] out = new byte[64];
        System.arraycopy(raw, 0, out, 0, Math.min(raw.length, 64));
        return out;
    }

    /**
     * 登录：发 72B 登录命令，在累积读缓冲里找 0x76768888 + type=16 + 载荷[4]。
     * PPCS_Read 超时返回 -3 时也可能已带回应答，所以不能按单次返回判断。
     */
    private boolean login() {
        byte[] payload = Cmd.login(cfg.pwd.getBytes(StandardCharsets.UTF_8), false, cfg.userId);
        int wr = writeCmd(Cmd.T_DEV_LOGIN, payload, true);
        if (wr < 0) {
            fail("发送登录命令失败（返回码 " + wr + "）");
            return false;
        }
        byte[] buf = new byte[512];
        int got = 0;
        long deadline = System.currentTimeMillis() + 6000;
        while (running.get() && System.currentTimeMillis() < deadline) {
            int[] len = {buf.length - got};
            int ret = PPCS_APIs.PPCS_Read(session, Cmd.CH_CMD, buf, len, 800);
            if (len[0] > 0) {
                got += len[0];
                int result = parseLoginAck(buf, got);
                if (result >= 0) {
                    Log.i(TAG, "login ack result=" + result);
                    if (result == 0) {
                        return true;
                    }
                    fail("设备登录被拒绝（结果码 " + result + "）");
                    return false;
                }
                if (got == buf.length) {
                    fail("登录应答异常（未找到登录结果）");
                    return false;
                }
            }
            if (ret != 0 && ret != -3) {
                fail("读取登录应答失败（返回码 " + ret + "）");
                return false;
            }
        }
        if (running.get()) {
            fail("设备登录超时（未收到应答）");
        }
        return false;
    }

    /** 在累积缓冲里找 IOCTRL_DEV_LOGIN 应答：24B 头 + 12B 载荷，载荷[0] 为结果码（原版 bArr[4]=payload[0]）。找不到返回 -1。 */
    private static int parseLoginAck(byte[] b, int len) {
        for (int i = 0; i + 24 + 12 <= len; i++) {
            if (readIntLE(b, i) != Cmd.DATA_HAND) {
                continue;
            }
            int plen = readIntLE(b, i + 4);
            int cmdType = readIntLE(b, i + 8);
            if (cmdType == Cmd.T_DEV_LOGIN && plen >= 12) {
                return b[i + 24] & 0xFF;
            }
        }
        return -1;
    }

    private int writeCmd(int type, byte[] payload, boolean log) {
        int s = session;
        if (s < 0) {
            return -1;
        }
        byte[] buf = Cmd.frame(type, payload);
        int r = PPCS_APIs.PPCS_Write(s, Cmd.CH_CMD, buf, buf.length);
        if (log) {
            Log.i(TAG, "cmd type=" + type + " ret=" + r);
        }
        return r;
    }

    /** 副摄读通道（CH5/CH6）：与原版 LiveVideoChannel(5) 一致，起独立线程；读失败只停该路，不影响主路。 */
    private void startSubReader(byte ch) {
        Thread t = new Thread(() -> readLoop(ch), "ppcs-live-" + ch);
        t.setDaemon(true);
        t.start();
    }

    /** 读实时通道 ch（2 主 / 5、6 副）：32B 头（len@4、pts@8 小端、sub@29）+ body；每帧回调 onFrame。 */
    private void readLoop(byte ch) {
        byte[] header = new byte[HEADER_LEN];
        int headerGot = 0;
        byte[] body = null;
        int bodyGot = 0;
        long frames = 0;
        long windowStart = System.currentTimeMillis();
        boolean sub = ch != Cmd.CH_LIVE;

        while (running.get()) {
            if (headerGot < HEADER_LEN) {
                int[] len = {HEADER_LEN - headerGot};
                int ret = PPCS_APIs.PPCS_Read(session, ch, header, len, 2000);
                if (ret != 0 && ret != -3) {
                    if (running.get()) {
                        if (sub) {
                            Log.w(TAG, "sub channel " + ch + " read stopped ret=" + ret);
                            return;
                        }
                        fail("读取视频失败（返回码 " + ret + "）");
                    }
                    return;
                }
                if (len[0] <= 0) {
                    maybeKeepAlive();
                    continue;
                }
                headerGot += len[0];
                if (headerGot < HEADER_LEN) {
                    continue;
                }
                int frameLen = readIntLE(header, 4);
                if (frameLen <= 0 || frameLen > MAX_FRAME) {
                    Log.w(TAG, "bad frame len=" + frameLen);
                    headerGot = 0;
                    continue;
                }
                body = new byte[frameLen];
                bodyGot = 0;
                continue;
            }

            int[] len = {body.length - bodyGot};
            int ret = PPCS_APIs.PPCS_Read(session, ch, body, len, 2000);
            if (ret != 0 && ret != -3) {
                if (running.get()) {
                    if (sub) {
                        Log.w(TAG, "sub channel " + ch + " read stopped ret=" + ret);
                        return;
                    }
                    fail("读取视频失败（返回码 " + ret + "）");
                }
                return;
            }
            if (len[0] <= 0) {
                maybeKeepAlive();
                continue;
            }
            bodyGot += len[0];
            if (bodyGot < body.length) {
                continue;
            }
            long pts = readIntLE(header, 8) & 0xFFFFFFFFL;
            int subId = header[29] & 0xFF;
            int vframeType = readIntLE(header, 12);
            if (vframeType == 0) {
                listener.onAudio(ch, body, readIntLE(header, 24), pts);
            } else {
                listener.onFrame(ch, body, pts, subId);
            }
            frames++;
            if (frames % 100 == 0) {
                long now = System.currentTimeMillis();
                float fps = 100000f / Math.max(1, now - windowStart);
                Log.i(TAG, "ch=" + ch + " frames=" + frames + " fps=" + String.format(Locale.US, "%.1f", fps)
                        + " sub=" + subId);
                windowStart = now;
            }
            headerGot = 0;
            body = null;
            bodyGot = 0;
            maybeKeepAlive();
        }
    }

    /**
     * 命令通道 CH=0 的应答读取：24B 头（DataHand/len/cmdType）+ payload；
     * 每条完整帧回调 onCmd。与 CH_LIVE 读帧线程并行，互不阻塞。
     */
    private void cmdLoop() {
        byte[] header = new byte[24];
        int headerGot = 0;
        int plen = 0;
        int cmdType = 0;
        byte[] payload = null;
        int payloadGot = 0;

        while (running.get()) {
            if (headerGot < 24) {
                int[] len = {24 - headerGot};
                int ret = PPCS_APIs.PPCS_Read(session, Cmd.CH_CMD, header, len, 1000);
                if (ret != 0 && ret != -3) {
                    return;
                }
                if (len[0] <= 0) {
                    continue;
                }
                headerGot += len[0];
                if (headerGot < 24) {
                    continue;
                }
                if (readIntLE(header, 0) != Cmd.DATA_HAND) {
                    headerGot = 0;
                    continue;
                }
                plen = readIntLE(header, 4);
                cmdType = readIntLE(header, 8);
                if (plen < 0 || plen > MAX_FRAME) {
                    Log.w(TAG, "bad cmd payload len=" + plen);
                    headerGot = 0;
                    continue;
                }
                payload = new byte[plen];
                payloadGot = 0;
                continue;
            }

            int[] len = {payload.length - payloadGot};
            int ret = PPCS_APIs.PPCS_Read(session, Cmd.CH_CMD, payload, len, 1000);
            if (ret != 0 && ret != -3) {
                return;
            }
            if (len[0] <= 0) {
                continue;
            }
            payloadGot += len[0];
            if (payloadGot < payload.length) {
                continue;
            }
            listener.onCmd(cmdType, payload);
            headerGot = 0;
            payload = null;
            payloadGot = 0;
        }
    }

    private void maybeKeepAlive() {
        long now = System.currentTimeMillis();
        if (now - lastKeepAliveMs > 5000) {
            lastKeepAliveMs = now;
            writeCmd(Cmd.T_KEEP_ALIVE, Cmd.keepAlive(keepAliveSeq++), false);
        }
    }

    /** 重起取流：停流再起流，逼设备立刻发新的 IDR。 */
    void restartLive() {
        writeCmd(Cmd.T_LIVE_STOP, new byte[] {0, 0, 0, 0}, false);
        sleep(250);
        writeCmd(Cmd.T_LIVE_START, Cmd.liveStart(cfg.resolution, 0, cfg.channel, padPwd()), true);
    }

    /** 清晰度切换：更新起流用的 resolution（SDK StreamResolution 0..3），随后调用 restartLive 生效。 */
    void setResolution(int resolution) {
        cfg.resolution = resolution;
    }

    int sendPtz(int action, int channel, int speed, int sub) {
        int s = session;
        if (s < 0) {
            return -1;
        }
        byte[] buf = Cmd.frame(Cmd.T_PTZ, Cmd.ptz(action, channel, speed, sub));
        return PPCS_APIs.PPCS_Write(s, Cmd.CH_CMD, buf, buf.length);
    }

    int sendZoomGet() {
        return writeCmd(Cmd.T_ZOOM_GET_REQ, Cmd.zoomGet(), true);
    }

    int sendZoomSet(int videoChn, int zoomChn, int zoomNum, int addZoom) {
        return writeCmd(Cmd.T_ZOOM_SET_REQ, Cmd.zoomSet(videoChn, zoomChn, zoomNum, addZoom), true);
    }

    int sendGotoPtzOrigin() {
        return writeCmd(Cmd.T_GOTO_PTZ_ORIGIN_REQ, Cmd.gotoPtzOrigin(0), true);
    }

    int sendAdjustPtz(int x, int y) {
        return writeCmd(Cmd.T_ADJUST_PTZ_REQ, Cmd.adjustPtz(1, x, y), true);
    }

    /** 查询工作模式：RESP(1537) 的 aovFrameSeconds 非 0 即为 AOV 设备（原版 Connect.java:600-610）。 */
    int sendWorkMode() {
        return writeCmd(Cmd.T_WORK_MODE_REQ, Cmd.workMode(), true);
    }

    /** 对讲开始：IOCTRL_SPEAKER START（cmd 6，16B 缓冲）。 */
    int speakerStart() {
        return writeCmd(Cmd.T_SPEAKER_START, Cmd.speakerStart(), true);
    }

    /** 对讲结束：IOCTRL_SPEAKER STOP（cmd 7，4B 全零）。 */
    int speakerStop() {
        return writeCmd(Cmd.T_SPEAKER_STOP, Cmd.speakerStop(), true);
    }

    /** 监听设备音频：IOCTRL_AUDIO START（cmd 4，4B 通道号；原版 LiveViewModel.startLiveAudio 传 0）。 */
    int audioStart() {
        return writeCmd(Cmd.T_AUDIO_START, Cmd.audioControl(0), true);
    }

    /** 停止监听设备音频：IOCTRL_AUDIO STOP（cmd 5）。 */
    int audioStop() {
        return writeCmd(Cmd.T_AUDIO_STOP, Cmd.audioControl(0), true);
    }

    /** 上行对讲音频：写 PPCS 通道 1（原版 TalkChannel CH=1）。 */
    int writeTalk(byte[] data) {
        int s = session;
        if (s < 0) {
            return -1;
        }
        return PPCS_APIs.PPCS_Write(s, CH_TALK, data, data.length);
    }

    private void fail(String detail) {
        errorReported = true;
        Log.e(TAG, "session error: " + detail);
        listener.onState(STATE_ERROR, detail);
    }

    private static int readIntLE(byte[] b, int off) {
        return (b[off] & 0xFF) | ((b[off + 1] & 0xFF) << 8) | ((b[off + 2] & 0xFF) << 16) | ((b[off + 3] & 0xFF) << 24);
    }

    private static void sleep(long ms) {
        try {
            Thread.sleep(ms);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
    }
}
