package com.monitoring.client.live;

import android.media.MediaCodec;
import android.media.MediaFormat;
import android.media.MediaMuxer;
import android.os.Build;
import android.os.SystemClock;
import android.util.Log;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.nio.ByteBuffer;

/**
 * 本地录像：把实时流里的 HEVC Annex-B access unit 直接封装成 MP4（MediaMuxer，不重编码）。
 * 参数集（VPS/SPS/PPS）从帧里抓，凑齐 CSD 才建轨道；时间戳用帧头 pts（ms）。
 * MediaMuxer 的 HEVC 支持自 API 24 起。
 */
final class StreamRecorder {
    private static final String TAG = "LiveNative";
    private static final int NAL_VPS = 32;
    private static final int NAL_SPS = 33;
    private static final int NAL_PPS = 34;

    private final File out;
    private final int width;
    private final int height;
    private final ByteArrayOutputStream csd = new ByteArrayOutputStream();
    private final MediaCodec.BufferInfo info = new MediaCodec.BufferInfo();
    private boolean hasVps;
    private boolean hasSps;
    private boolean hasPps;

    private MediaMuxer muxer;
    private int track = -1;
    private boolean muxerStarted;
    private boolean stopped;
    /** 录像时间轴用本机单调时钟：设备帧头 pts 在实测里基本不变，直接拿它当 pts 会得到 0 时长的 MP4。 */
    private final long startedAtMs = SystemClock.elapsedRealtime();
    private int samples;
    private int bytes;

    StreamRecorder(File out, int width, int height) {
        this.out = out;
        this.width = width > 0 ? width : 640;
        this.height = height > 0 ? height : 360;
    }

    /** 是否能录（API 24+ 才有 HEVC muxer）。 */
    static boolean supported() {
        return Build.VERSION.SDK_INT >= Build.VERSION_CODES.N;
    }

    File file() {
        return out;
    }

    int samples() {
        return samples;
    }

    int bytes() {
        return bytes;
    }

    /**
     * 喂一个 Annex-B access unit。返回 true 表示已写入 muxer。
     * pts 取「距开始录像的毫秒数」，保证 15fps 的帧在 MP4 里得到正确时长。
     */
    boolean write(byte[] data) {
        if (stopped || data == null || data.length == 0) {
            return false;
        }
        collectParameterSets(data);
        if (!muxerStarted && !startMuxer()) {
            return false;
        }
        long ptsUs = (SystemClock.elapsedRealtime() - startedAtMs) * 1000L;
        if (ptsUs < 0) {
            ptsUs = 0;
        }
        boolean key = isKeyFrame(data);
        info.set(0, data.length, ptsUs, key ? MediaCodec.BUFFER_FLAG_KEY_FRAME : 0);
        try {
            muxer.writeSampleData(track, ByteBuffer.wrap(data), info);
            samples++;
            bytes += data.length;
            return true;
        } catch (RuntimeException e) {
            Log.w(TAG, "recorder write failed: " + e.getMessage());
            return false;
        }
    }

    void stop() {
        if (stopped) {
            return;
        }
        stopped = true;
        if (muxer != null) {
            try {
                if (muxerStarted) {
                    muxer.stop();
                }
            } catch (RuntimeException e) {
                Log.w(TAG, "recorder stop failed: " + e.getMessage());
            }
            try {
                muxer.release();
            } catch (RuntimeException e) {
                Log.w(TAG, "recorder release failed: " + e.getMessage());
            }
            muxer = null;
        }
        muxerStarted = false;
        Log.i(TAG, "recorder stopped samples=" + samples + " bytes=" + bytes);
    }

    private boolean startMuxer() {
        if (!(hasVps && hasSps && hasPps)) {
            return false;
        }
        try {
            muxer = new MediaMuxer(out.getAbsolutePath(), MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4);
            MediaFormat format = MediaFormat.createVideoFormat("video/hevc", width, height);
            format.setByteBuffer("csd-0", ByteBuffer.wrap(csd.toByteArray()));
            track = muxer.addTrack(format);
            muxer.start();
            muxerStarted = true;
            Log.i(TAG, "recorder started " + width + "x" + height + " csd=" + csd.size());
            return true;
        } catch (Exception e) {
            // MediaMuxer 构造会抛 IOException（文件不可写 / 路径非法），连同 IllegalState 一起按失败处理
            Log.w(TAG, "recorder start failed: " + e.getMessage());
            if (muxer != null) {
                try {
                    muxer.release();
                } catch (RuntimeException ignored) {
                    // 已经失败，释放再报错没有意义
                }
                muxer = null;
            }
            stopped = true;
            return false;
        }
    }

    /** 遍历 Annex-B 的 NAL，抓 VPS/SPS/PPS 拼 CSD，并判断是否含关键帧（IDR/CRA）。 */
    private void collectParameterSets(byte[] data) {
        int i = 0;
        while (i + 4 < data.length) {
            int sc = startCodeLen(data, i);
            if (sc == 0) {
                i++;
                continue;
            }
            int start = i + sc;
            int next = findStartCode(data, start);
            int end = next < 0 ? data.length : next;
            if (start + 2 <= end) {
                int type = (data[start] >> 1) & 0x3F;
                if (type == NAL_VPS && !hasVps) {
                    appendCsv(data, i, end);
                    hasVps = true;
                } else if (type == NAL_SPS && !hasSps) {
                    appendCsv(data, i, end);
                    hasSps = true;
                } else if (type == NAL_PPS && !hasPps) {
                    appendCsv(data, i, end);
                    hasPps = true;
                }
            }
            i = end;
        }
    }

    private void appendCsv(byte[] data, int from, int to) {
        // 统一用 4 字节起始码
        csd.write(0);
        csd.write(0);
        csd.write(0);
        csd.write(1);
        csd.write(data, from + startCodeLen(data, from), to - from - startCodeLen(data, from));
    }

    private static boolean isKeyFrame(byte[] data) {
        int i = 0;
        while (i + 4 < data.length) {
            int sc = startCodeLen(data, i);
            if (sc == 0) {
                i++;
                continue;
            }
            int start = i + sc;
            if (start + 2 <= data.length) {
                int type = (data[start] >> 1) & 0x3F;
                if (type == 19 || type == 20 || type == 21) {
                    return true;
                }
            }
            int next = findStartCode(data, start);
            if (next < 0) {
                break;
            }
            i = next;
        }
        return false;
    }

    private static int startCodeLen(byte[] d, int i) {
        if (i + 4 <= d.length && d[i] == 0 && d[i + 1] == 0 && d[i + 2] == 0 && d[i + 3] == 1) {
            return 4;
        }
        if (i + 3 <= d.length && d[i] == 0 && d[i + 1] == 0 && d[i + 2] == 1) {
            return 3;
        }
        return 0;
    }

    private static int findStartCode(byte[] d, int from) {
        for (int i = from; i + 3 < d.length; i++) {
            if (startCodeLen(d, i) > 0) {
                return i;
            }
        }
        return -1;
    }
}
