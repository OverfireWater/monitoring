package com.monitoring.client.live;

import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioTrack;
import android.util.Log;

import java.util.concurrent.ArrayBlockingQueue;

/**
 * 设备音频播放：实时通道里 VFrameType==0 的帧是设备音频（原版 onAudioDataComeCall），
 * 按 AVCodecID 解码成 PCM 后交给 AudioTrack。目前支持 G711A(82) / G711U(81) / PCM16(84)。
 */
final class AudioPlayer {
    private static final String TAG = "LiveNative";
    private static final int SAMPLE_RATE = 8000;

    private final ArrayBlockingQueue<short[]> queue = new ArrayBlockingQueue<>(64);
    private volatile boolean running;
    private AudioTrack track;
    private Thread worker;
    private int loggedCodec = -1;

    void start() {
        if (running) {
            return;
        }
        int minBuf = AudioTrack.getMinBufferSize(SAMPLE_RATE,
                AudioFormat.CHANNEL_OUT_MONO, AudioFormat.ENCODING_PCM_16BIT);
        track = new AudioTrack(AudioManager.STREAM_MUSIC, SAMPLE_RATE,
                AudioFormat.CHANNEL_OUT_MONO, AudioFormat.ENCODING_PCM_16BIT,
                Math.max(minBuf, 3200), AudioTrack.MODE_STREAM);
        track.play();
        running = true;
        worker = new Thread(this::loop, "live-audio");
        worker.setDaemon(true);
        worker.start();
        Log.i(TAG, "audio player start rate=" + SAMPLE_RATE + " buf=" + Math.max(minBuf, 3200));
    }

    void stop() {
        running = false;
        queue.clear();
        Thread w = worker;
        worker = null;
        if (w != null) {
            w.interrupt();
        }
        AudioTrack t = track;
        track = null;
        if (t != null) {
            try {
                t.stop();
            } catch (RuntimeException e) {
                Log.w(TAG, "audio stop: " + e.getMessage());
            }
            try {
                t.release();
            } catch (RuntimeException e) {
                Log.w(TAG, "audio release: " + e.getMessage());
            }
        }
    }

    /** 喂一帧设备音频 body（codecId 来自 32B 头 @24）。 */
    void feed(byte[] data, int codecId) {
        if (!running || data == null || data.length == 0) {
            return;
        }
        if (codecId != loggedCodec) {
            loggedCodec = codecId;
            Log.i(TAG, "audio codec=" + codecId + " len=" + data.length);
        }
        short[] pcm;
        if (codecId == 82) {
            pcm = decodeAlaw(data);
        } else if (codecId == 81) {
            pcm = decodeUlaw(data);
        } else if (codecId == 84) {
            int n = data.length / 2;
            pcm = new short[n];
            for (int i = 0; i < n; i++) {
                pcm[i] = (short) ((data[2 * i] & 0xFF) | (data[2 * i + 1] << 8));
            }
        } else {
            return;
        }
        if (pcm.length > 0) {
            queue.offer(pcm);
        }
    }

    private void loop() {
        while (running) {
            try {
                short[] pcm = queue.take();
                AudioTrack t = track;
                if (t != null && running) {
                    t.write(pcm, 0, pcm.length);
                }
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                return;
            } catch (RuntimeException e) {
                Log.w(TAG, "audio write: " + e.getMessage());
                return;
            }
        }
    }

    static short[] decodeAlaw(byte[] in) {
        short[] out = new short[in.length];
        for (int i = 0; i < in.length; i++) {
            out[i] = alaw2linear(in[i]);
        }
        return out;
    }

    static short[] decodeUlaw(byte[] in) {
        short[] out = new short[in.length];
        for (int i = 0; i < in.length; i++) {
            out[i] = ulaw2linear(in[i]);
        }
        return out;
    }

    /** G.711 A-law → PCM16。 */
    static short alaw2linear(byte aVal) {
        int t = (aVal & 0xFF) ^ 0x55;
        int t2 = (t & 0x0F) << 4;
        int seg = (t & 0x70) >> 4;
        switch (seg) {
            case 0:
                t2 += 8;
                break;
            case 1:
                t2 += 0x108;
                break;
            default:
                t2 += 0x108;
                t2 <<= seg - 1;
                break;
        }
        return (short) ((t & 0x80) != 0 ? t2 : -t2);
    }

    /** G.711 μ-law → PCM16。 */
    static short ulaw2linear(byte uVal) {
        int u = (~uVal) & 0xFF;
        int t = ((u & 0x0F) << 3) + 0x84;
        t <<= (u & 0x70) >> 4;
        return (short) ((u & 0x80) != 0 ? (0x84 - t) : (t - 0x84));
    }

    private static final int[] SEG_END = {0xFF, 0x1FF, 0x3FF, 0x7FF, 0xFFF, 0x1FFF, 0x3FFF, 0x7FFF};

    /** PCM16 → G.711 A-law（对讲上行用，原版 Talk 音频帧 VFrameType=82=G711A）。 */
    static byte[] encodeAlaw(short[] pcm, int len) {
        byte[] out = new byte[len];
        for (int i = 0; i < len; i++) {
            out[i] = linear2alaw(pcm[i]);
        }
        return out;
    }

    static byte linear2alaw(short pcmVal) {
        int mask;
        int pcm = pcmVal;
        if (pcm >= 0) {
            mask = 0xD5;
        } else {
            mask = 0x55;
            pcm = -pcm - 1;
        }
        int seg = 8;
        for (int i = 0; i < SEG_END.length; i++) {
            if (pcm <= SEG_END[i]) {
                seg = i;
                break;
            }
        }
        if (seg >= 8) {
            return (byte) (0x7F ^ mask);
        }
        int aval = seg << 4;
        if (seg < 2) {
            aval |= (pcm >> 4) & 0x0F;
        } else {
            aval |= (pcm >> (seg + 3)) & 0x0F;
        }
        return (byte) (aval ^ mask);
    }
}
