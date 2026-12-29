package com.monitoring.client.live;

import android.media.MediaCodec;
import android.media.MediaFormat;
import android.util.Log;
import android.view.Surface;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.Arrays;

/**
 * MediaCodec HEVC 解码器：从帧流里收集 VPS/SPS/PPS，等参数集 + 第一个 IDR 再 configure，
 * 之后把每个 Annex-B access unit 喂给解码器并渲染到 Surface。
 */
final class HevcDecoder {
    private static final String TAG = "LiveNative";
    private static final String MIME = "video/hevc";
    private static final int DEFAULT_WIDTH = 640;
    private static final int DEFAULT_HEIGHT = 360;
    private static final int NAL_VPS = 32;
    private static final int NAL_SPS = 33;
    private static final int NAL_PPS = 34;
    private static final byte[] START_CODE = {0, 0, 0, 1};

    private final Object lock = new Object();
    private final Surface surface;
    private final MediaCodec.BufferInfo bufferInfo = new MediaCodec.BufferInfo();
    private MediaCodec codec;
    private byte[] vps;
    private byte[] sps;
    private byte[] pps;
    private volatile int width;
    private volatile int height;
    private boolean configured;
    private boolean released;

    HevcDecoder(Surface surface) {
        this.surface = surface;
    }

    /** 当前解码分辨率；SPS 未解析时为 0，显示层退回 640×360。 */
    int getWidth() {
        return width;
    }

    int getHeight() {
        return height;
    }

    /**
     * 喂一个完整 Annex-B access unit（pts 单位 ms）。
     * 返回 true 表示该帧已交给解码器（参数集/首个 IDR 之前返回 false）。
     */
    boolean feed(byte[] data, long ptsMs) throws UnsupportedHevcException {
        synchronized (lock) {
            if (released) {
                return false;
            }
            if (!configured) {
                boolean hasIdr = collectParameterSets(data);
                if (vps == null || sps == null || pps == null || !hasIdr) {
                    return false; // 继续等参数集与第一个 IDR
                }
                configure();
            }
            queueAccessUnit(data, ptsMs);
            return true;
        }
    }

    private void configure() throws UnsupportedHevcException {
        MediaFormat format = MediaFormat.createVideoFormat(MIME, width, height);
        format.setByteBuffer("csd-0", ByteBuffer.wrap(buildCsd()));
        MediaCodec c = null;
        try {
            c = MediaCodec.createDecoderByType(MIME);
            c.configure(format, surface, null, 0);
            c.start();
            codec = c;
            configured = true;
            Log.i(TAG, "decoder configured " + width + "x" + height);
        } catch (IOException | RuntimeException e) {
            if (c != null) {
                try {
                    c.release();
                } catch (RuntimeException re) {
                    Log.w(TAG, "codec release: " + re);
                }
            }
            throw new UnsupportedHevcException("HEVC 解码器不可用: " + e.getMessage(), e);
        }
    }

    /** csd-0 = VPS + SPS + PPS，每段带 00 00 00 01 起始码。 */
    private byte[] buildCsd() {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        appendNal(out, vps);
        appendNal(out, sps);
        appendNal(out, pps);
        return out.toByteArray();
    }

    private static void appendNal(ByteArrayOutputStream out, byte[] nal) {
        out.write(START_CODE, 0, START_CODE.length);
        out.write(nal, 0, nal.length);
    }

    /** 扫描 Annex-B NAL：收集参数集，返回本帧是否含随机接入点（16/17/19/20/21）。 */
    private boolean collectParameterSets(byte[] data) {
        boolean hasIdr = false;
        int n = data.length;
        int i = 0;
        while (i + 2 < n) {
            if (data[i] != 0 || data[i + 1] != 0) {
                i++;
                continue;
            }
            int scLen;
            if (data[i + 2] == 1) {
                scLen = 3;
            } else if (data[i + 2] == 0 && i + 3 < n && data[i + 3] == 1) {
                scLen = 4;
            } else {
                i++;
                continue;
            }
            int nalStart = i + scLen;
            int nalEnd = n;
            for (int j = nalStart + 2; j + 2 < n; j++) {
                if (data[j] == 0 && data[j + 1] == 0
                        && (data[j + 2] == 1
                        || (data[j + 2] == 0 && j + 3 < n && data[j + 3] == 1))) {
                    nalEnd = j;
                    break;
                }
            }
            if (nalStart + 2 <= nalEnd) {
                int type = (data[nalStart] >> 1) & 0x3F;
                if (type == NAL_VPS) {
                    vps = Arrays.copyOfRange(data, nalStart, nalEnd);
                } else if (type == NAL_SPS) {
                    sps = Arrays.copyOfRange(data, nalStart, nalEnd);
                    updateSpsSize(sps);
                } else if (type == NAL_PPS) {
                    pps = Arrays.copyOfRange(data, nalStart, nalEnd);
                } else if (type == 16 || type == 17 || type == 19 || type == 20 || type == 21) {
                    hasIdr = true;
                }
            }
            i = nalEnd;
        }
        return hasIdr;
    }

    /** 用 SPS 解析宽高；失败时退回 640x360 并在日志标注（不静默）。 */
    private void updateSpsSize(byte[] spsNal) {
        int[] wh = HevcSps.parseDimensions(spsNal);
        if (wh != null) {
            if (width != wh[0] || height != wh[1]) {
                width = wh[0];
                height = wh[1];
                Log.i(TAG, "sps size=" + width + "x" + height);
            }
            return;
        }
        if (width <= 0 || height <= 0) {
            width = DEFAULT_WIDTH;
            height = DEFAULT_HEIGHT;
            Log.w(TAG, "SPS 解析失败，退回 " + DEFAULT_WIDTH + "x" + DEFAULT_HEIGHT);
        }
    }

    private void queueAccessUnit(byte[] data, long ptsMs) {
        long ptsUs = ptsMs * 1000L;
        long deadline = System.currentTimeMillis() + 2000;
        while (true) {
            if (released || codec == null) {
                return;
            }
            int inIdx = codec.dequeueInputBuffer(10_000);
            if (inIdx >= 0) {
                ByteBuffer in = codec.getInputBuffer(inIdx);
                if (in == null) {
                    Log.w(TAG, "input buffer null idx=" + inIdx);
                    return;
                }
                in.clear();
                if (data.length > in.capacity()) {
                    Log.w(TAG, "frame too large: " + data.length + " > " + in.capacity());
                    codec.queueInputBuffer(inIdx, 0, 0, ptsUs, 0);
                } else {
                    in.put(data);
                    codec.queueInputBuffer(inIdx, 0, data.length, ptsUs, 0);
                }
                break;
            }
            drainOutput();
            if (System.currentTimeMillis() > deadline) {
                Log.w(TAG, "dequeueInputBuffer timeout");
                break;
            }
        }
        drainOutput();
    }

    private void drainOutput() {
        MediaCodec c = codec;
        if (c == null) {
            return;
        }
        while (true) {
            int outIdx = c.dequeueOutputBuffer(bufferInfo, 0);
            if (outIdx == MediaCodec.INFO_TRY_AGAIN_LATER) {
                return;
            }
            if (outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                MediaFormat f = c.getOutputFormat();
                if (f.containsKey(MediaFormat.KEY_WIDTH) && f.containsKey(MediaFormat.KEY_HEIGHT)) {
                    int w = f.getInteger(MediaFormat.KEY_WIDTH);
                    int h = f.getInteger(MediaFormat.KEY_HEIGHT);
                    if (w != width || h != height) {
                        width = w;
                        height = h;
                        Log.i(TAG, "output size=" + width + "x" + height);
                    }
                }
                continue;
            }
            if (outIdx == MediaCodec.INFO_OUTPUT_BUFFERS_CHANGED) {
                continue; // API 21+ 已弃用，忽略即可
            }
            if (outIdx < 0) {
                return;
            }
            boolean eos = (bufferInfo.flags & MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0;
            c.releaseOutputBuffer(outIdx, true); // true = 渲染到 Surface
            if (eos) {
                return;
            }
        }
    }

    /** 停止并释放解码器；先 flush 再 stop/release，避免 Surface 重建时留状态。 */
    void release() {
        synchronized (lock) {
            if (released) {
                return;
            }
            released = true;
            MediaCodec c = codec;
            codec = null;
            configured = false;
            if (c == null) {
                return;
            }
            try {
                c.flush();
            } catch (RuntimeException e) {
                Log.w(TAG, "codec flush: " + e);
            }
            try {
                c.stop();
            } catch (RuntimeException e) {
                Log.w(TAG, "codec stop: " + e);
            }
            try {
                c.release();
            } catch (RuntimeException e) {
                Log.w(TAG, "codec release: " + e);
            }
        }
    }
}
