package com.monitoring.client.live;

import java.util.Arrays;

/** HEVC SPS 最小解析：只取 pic_width_in_luma_samples / pic_height_in_luma_samples。 */
final class HevcSps {
    private HevcSps() {}

    /**
     * 入参是去掉起始码的 NAL（含 2B NAL 头）。解析失败返回 null。
     * SPS 字段顺序：4+3+1 位固定头 → profile_tier_level → ue(sps_id)、ue(chroma_format_idc)
     * （为 3 时再 1 位）→ ue(width)、ue(height)。
     */
    static int[] parseDimensions(byte[] nal) {
        if (nal == null || nal.length < 4 || ((nal[0] >> 1) & 0x3F) != 33) {
            return null;
        }
        try {
            BitReader r = new BitReader(removeEmulationPrevention(nal, 2, nal.length));
            r.skip(4); // sps_video_parameter_set_id
            int maxSubLayersMinus1 = r.u(3);
            r.skip(1); // sps_temporal_id_nesting_flag
            skipProfileTierLevel(r, maxSubLayersMinus1);
            r.ue(); // sps_seq_parameter_set_id
            int chromaFormatIdc = r.ue();
            if (chromaFormatIdc == 3) {
                r.skip(1); // separate_colour_plane_flag
            }
            int width = r.ue();
            int height = r.ue();
            if (width <= 0 || height <= 0 || width > 8192 || height > 8192) {
                return null;
            }
            return new int[] {width, height};
        } catch (RuntimeException e) {
            return null;
        }
    }

    /**
     * profile_tier_level：2+1+5+32+4 位固定，约束位三种分支的总长都是 43 位，
     * 之后是 1 位 inbld/保留位与 8 位 level_idc；maxNumSubLayersMinus1>0 时再跳子层。
     */
    private static void skipProfileTierLevel(BitReader r, int maxSubLayersMinus1) {
        r.skip(2 + 1 + 5); // general_profile_space / tier_flag / profile_idc
        r.skip(32); // general_profile_compatibility_flag[0..31]
        r.skip(4); // progressive / interlaced / non_packed / frame_only
        r.skip(43); // 约束位（profile 4..11 / 2 / 其余分支合计均为 43 位）
        r.skip(1); // general_inbld_flag 或 general_reserved_zero_bit
        r.skip(8); // general_level_idc
        if (maxSubLayersMinus1 <= 0) {
            return;
        }
        boolean[] profilePresent = new boolean[maxSubLayersMinus1];
        boolean[] levelPresent = new boolean[maxSubLayersMinus1];
        for (int i = 0; i < maxSubLayersMinus1; i++) {
            profilePresent[i] = r.u(1) == 1;
            levelPresent[i] = r.u(1) == 1;
        }
        for (int i = maxSubLayersMinus1; i < 8; i++) {
            r.skip(2); // reserved_zero_2bits
        }
        for (int i = 0; i < maxSubLayersMinus1; i++) {
            if (profilePresent[i]) {
                skipProfileTierLevel(r, 0);
            }
            if (levelPresent[i]) {
                r.skip(8); // sub_layer_level_idc
            }
        }
    }

    /** 去掉 0x000003 的防竞争字节（00 00 03 → 00 00）。 */
    private static byte[] removeEmulationPrevention(byte[] src, int off, int end) {
        byte[] out = new byte[end - off];
        int n = 0;
        int zeros = 0;
        for (int i = off; i < end; i++) {
            int b = src[i] & 0xFF;
            if (zeros >= 2 && b == 0x03) {
                zeros = 0;
                continue;
            }
            out[n++] = (byte) b;
            zeros = (b == 0) ? zeros + 1 : 0;
        }
        return Arrays.copyOf(out, n);
    }

    private static final class BitReader {
        private final byte[] data;
        private int bitPos;

        BitReader(byte[] data) {
            this.data = data;
        }

        void skip(int n) {
            if (n < 0 || bitPos + n > data.length * 8) {
                throw new IllegalStateException("SPS 越界");
            }
            bitPos += n;
        }

        int u(int n) {
            int v = 0;
            for (int i = 0; i < n; i++) {
                int idx = bitPos >> 3;
                if (idx >= data.length) {
                    throw new IllegalStateException("SPS 越界");
                }
                v = (v << 1) | ((data[idx] >> (7 - (bitPos & 7))) & 1);
                bitPos++;
            }
            return v;
        }

        /** 无符号指数哥伦布。 */
        int ue() {
            int zeros = 0;
            while (u(1) == 0) {
                zeros++;
                if (zeros > 30) {
                    throw new IllegalStateException("SPS ue 过长");
                }
            }
            if (zeros == 0) {
                return 0;
            }
            return (1 << zeros) - 1 + u(zeros);
        }
    }
}
