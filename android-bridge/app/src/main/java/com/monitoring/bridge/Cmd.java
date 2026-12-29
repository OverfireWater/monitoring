package com.monitoring.bridge;

import java.nio.ByteBuffer;
import java.nio.ByteOrder;

/** PPCS 命令通道组包（22 号取证：24B 头 + 小端）。 */
final class Cmd {
    static final int DATA_HAND = 1987479688; // 0x76768888
    static final byte CH_CMD = 0;
    static final byte CH_LIVE = 2;

    static final int T_DEV_LOGIN = 16;
    static final int T_LIVE_START = 1;
    static final int T_LIVE_STOP = 3;
    static final int T_PTZ = 4097;
    static final int T_KEEP_ALIVE = 914;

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

    /** IOCTRL_LIVE start：resolution/streamType/channel i32 + extra@20（84B 带 extra）。 */
    static byte[] liveStart(int resolution, int streamType, int channel, byte[] extra) {
        int n = extra == null ? 20 : 84;
        ByteBuffer b = ByteBuffer.allocate(n).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(resolution);
        b.putInt(streamType);
        b.putInt(channel);
        if (extra != null) {
            b.position(20);
            b.put(extra, 0, Math.min(extra.length, 64));
        }
        return b.array();
    }

    /** IOTYPE_USER_IPCAM_PTZ_COMMAND：action, 8, 0×3, p1, p2, p3 = 8B。 */
    static byte[] ptz(int action, int p1, int p2, int p3) {
        return new byte[] {
            (byte) action, (byte) 8, 0, 0, 0, (byte) p1, (byte) p2, (byte) p3
        };
    }

    /** STimeDay：year i16 / month / day / wday / hour / min / sec（本地时区，8B）。 */
    static byte[] timeBytes(long epochSec) {
        java.util.Calendar c = java.util.Calendar.getInstance();
        c.setTimeInMillis(epochSec * 1000L);
        ByteBuffer b = ByteBuffer.allocate(8).order(ByteOrder.LITTLE_ENDIAN);
        b.putShort((short) c.get(java.util.Calendar.YEAR));
        b.put((byte) (c.get(java.util.Calendar.MONTH) + 1));
        b.put((byte) c.get(java.util.Calendar.DAY_OF_MONTH));
        b.put((byte) c.get(java.util.Calendar.DAY_OF_WEEK));
        b.put((byte) c.get(java.util.Calendar.HOUR_OF_DAY));
        b.put((byte) c.get(java.util.Calendar.MINUTE));
        b.put((byte) c.get(java.util.Calendar.SECOND));
        return b.array();
    }

    /** LISTEVENT_REQ(792)：int channel + 起止时间 + int 0 = 24B。 */
    static byte[] listEvents(int channel, long fromSec, long toSec) {
        ByteBuffer b = ByteBuffer.allocate(24).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(channel);
        b.put(timeBytes(fromSec));
        b.put(timeBytes(toSec));
        b.putInt(0);
        return b.array();
    }

    /** RECORD_PLAYCONTROL(794)：cmd + channel + param + 时间 + 2 字节 + userId 低 16 位 = 24B。 */
    static byte[] playControl(int cmd, int channel, int param, long atSec, int userId) {
        ByteBuffer b = ByteBuffer.allocate(24).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(cmd);
        b.putInt(channel);
        b.putInt(param);
        b.put(timeBytes(atSec));
        b.put((byte) 0);
        b.put((byte) 0);
        b.position(22);
        b.putShort((short) (userId & 0xFFFF));
        return b.array();
    }

    static byte[] keepAlive(int seq) {
        ByteBuffer b = ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN);
        b.putInt(seq);
        return b.array();
    }
}
