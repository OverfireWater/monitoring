package com.monitoring.client.live;

import java.nio.ByteBuffer;
import java.nio.ByteOrder;

/** PPCS 命令通道组包（24B 头 + 小端；沿用桥接取证的字段与长度）。 */
final class Cmd {
    /** 24B 头里的固定魔数，后接 payload 长度与命令类型。 */
    static final int DATA_HAND = 0x76768888;
    static final byte CH_CMD = 0;
    static final byte CH_LIVE = 2;

    static final int T_DEV_LOGIN = 16;
    static final int T_LIVE_START = 1;
    static final int T_LIVE_STOP = 3;
    static final int T_PTZ = 4097;
    static final int T_KEEP_ALIVE = 914;

    // 变焦：IOTYPE_USER_ZOOM_INFO_REQ（原版 CMD.java:3109-3138）。
    static final int T_ZOOM_GET_REQ = 33220;
    static final int T_ZOOM_SET_REQ = 33218;
    static final int T_ZOOM_GET_RESP = 33221;
    static final int T_ZOOM_SET_RESP = 33219;

    // 云台通道查询：IOTYPE_GET_PTZ_INFO（原版 CMD.java:964-1030；RESP 里 count + 每项 12B）。
    static final int T_GET_PTZ_INFO_REQ = 4112;
    static final int T_GET_PTZ_INFO_RESP = 4113;

    // 云台校准：IOTYPE_GOTO_PTZ_ORIGIN / IOTYPE_ADJUST_PTZ（原版 CMD.java:1123-1169）。
    static final int T_GOTO_PTZ_ORIGIN_REQ = 4110;
    static final int T_GOTO_PTZ_ORIGIN_RESP = 4111;
    static final int T_ADJUST_PTZ_REQ = 4108;
    static final int T_ADJUST_PTZ_RESP = 4109;

    // 工作模式：IOTYPE_USER_IPCAM_GET_BATTRY_WORK_MODE（原版 Connect.java:600-610；RESP 的 aovFrameSeconds 判 AOV）。
    static final int T_WORK_MODE_REQ = 1536;
    static final int T_WORK_MODE_RESP = 1537;

    // 对讲：IOCTRL_SPEAKER（原版 CMD.IOCTRL_SPEAKER：START=6 / STOP=7）。
    static final int T_SPEAKER_START = 6;
    static final int T_SPEAKER_STOP = 7;

    // 监听设备音频：IOCTRL_AUDIO（原版 START=4 / STOP=5，4B 通道号；不开则设备不发音频帧）。
    static final int T_AUDIO_START = 4;
    static final int T_AUDIO_STOP = 5;

    private Cmd() {}

    static byte[] frame(int cmdType, byte[] payload) {
        ByteBuffer b = ByteBuffer.allocate(payload.length + 24).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(DATA_HAND);
        b.putInt(payload.length);
        b.putInt(cmdType);
        b.putInt(0);
        b.putInt(0);
        b.putInt(0);
        b.put(payload);
        return b.array();
    }

    /** IOCTRL_DEV_LOGIN：pwd[64] + bool@64 + userId i32@68 = 72B。 */
    static byte[] login(byte[] pwd, boolean isShare, int userId) {
        ByteBuffer b = ByteBuffer.allocate(72).order(ByteOrder.LITTLE_ENDIAN);
        b.put(pwd, 0, Math.min(pwd.length, 64));
        b.position(64);
        b.put((byte) (isShare ? 1 : 0));
        b.position(68);
        b.putInt(userId);
        return b.array();
    }

    /**
     * IOCTRL_LIVE start，按原版 SDK `IOCTRL_LIVE.createBuffer(res, streamType, i, channel, pwd, userId)` 的布局：
     * res i32@0 / streamType i32@4 / i i32@8（原版恒 0）/ 0 i32@12 / 通道单字节@16（0→224,1→196,2→164,3→100）
     * / userId 低 16 位@18 / pwd@20（84B，不足补零）。通道不在 offset 8，见 CMD.java:110-140。
     */
    static byte[] liveStart(int resolution, int streamType, int channel, byte[] extra) {
        int n = extra == null ? 20 : 84;
        ByteBuffer b = ByteBuffer.allocate(n).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(resolution);
        b.putInt(streamType);
        b.putInt(0);
        b.putInt(0);
        // channel=0 时与 SDK 5 参 createBuffer（不带通道）一致，字节留 0；>0 才写通道编码字节。
        int chByte = channel == 1 ? 196 : channel == 2 ? 164 : channel == 3 ? 100 : 0;
        b.put((byte) chByte);
        if (extra != null) {
            b.position(20);
            b.put(extra, 0, Math.min(extra.length, 64));
        }
        return b.array();
    }

    /** IOTYPE_USER_IPCAM_PTZ_COMMAND：action, 8, 0×3, channel, speed, sub = 8B（原版口径）。 */
    static byte[] ptz(int action, int channel, int speed, int sub) {
        return new byte[] {
            (byte) action, (byte) 8, 0, 0, 0, (byte) channel, (byte) speed, (byte) sub
        };
    }

    /** 保活：4B 递增序号。 */
    static byte[] keepAlive(int seq) {
        ByteBuffer b = ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(seq);
        return b.array();
    }

    /** IOTYPE_GET_PTZ_INFO_REQ：原版 createBuffer() 固定 16B 全零。 */
    static byte[] ptzInfoGet() {
        return new byte[16];
    }

    /** IOTYPE_USER_GET_ZOOM_INFO_REQ：原版 createBuffer() 固定 16B 全零。 */
    static byte[] zoomGet() {
        return new byte[16];
    }

    /** IOTYPE_USER_SET_ZOOM_INFO_REQ：videoChn i32 + zoomChn,zoomNum,addZoom,0 = 8B。 */
    static byte[] zoomSet(int videoChn, int zoomChn, int zoomNum, int addZoom) {
        ByteBuffer b = ByteBuffer.allocate(8).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(videoChn);
        b.put((byte) zoomChn);
        b.put((byte) zoomNum);
        b.put((byte) addZoom);
        b.put((byte) 0);
        return b.array();
    }

    /** IOTYPE_GOTO_PTZ_ORIGIN_REQ：4B i32（原版 autoAdjustInit 传 0）。 */
    static byte[] gotoPtzOrigin(int i) {
        ByteBuffer b = ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(i);
        return b.array();
    }

    /** IOTYPE_ADJUST_PTZ_REQ：i32 + short x + short y = 8B（原版 setAdJustPosition(did,1,x,y)）。 */
    static byte[] adjustPtz(int i, int x, int y) {
        ByteBuffer b = ByteBuffer.allocate(8).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(i);
        b.putShort((short) x);
        b.putShort((short) y);
        return b.array();
    }

    /** IOTYPE_USER_IPCAM_GET_BATTRY_WORK_MODE_REQ：原版 createBuffer() 固定 4B 全零。 */
    static byte[] workMode() {
        ByteBuffer b = ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(0);
        return b.array();
    }

    /** IOCTRL_SPEAKER start：原版 16B —— 0 / 82(G711A) / option / 0。 */
    static byte[] speakerStart() {
        ByteBuffer b = ByteBuffer.allocate(16).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(0);
        b.putInt(82);
        b.putInt(0);
        b.putInt(0);
        return b.array();
    }

    /** IOCTRL_SPEAKER stop：原版 4B 全零。 */
    static byte[] speakerStop() {
        ByteBuffer b = ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(0);
        return b.array();
    }

    /** 对讲上行音频帧：16B 头（AudioFrame.getDate()：flag / len / pts / type）+ G711A payload。 */
    static byte[] talkFrame(byte[] g711, int len) {
        ByteBuffer b = ByteBuffer.allocate(16 + len).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(AUDIO_FRAME_FLAG);
        b.putInt(len);
        b.putInt(0);
        b.putInt(82);
        b.put(g711, 0, len);
        return b.array();
    }

    /** IOCTRL_AUDIO start/stop：原版 createBuffer(i) 固定 4B 通道号（LiveViewModel 传 0）。 */
    static byte[] audioControl(int channel) {
        ByteBuffer b = ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(channel);
        return b.array();
    }

    /** 原版 AVFrame.P2PKIT_AUDIO_FRAME_FLAG。 */
    static final int AUDIO_FRAME_FLAG = 428216306;
}
