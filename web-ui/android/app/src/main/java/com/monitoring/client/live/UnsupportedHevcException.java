package com.monitoring.client.live;

/** 本机没有可用的 HEVC 解码器 / 解码器 configure 失败；播放页据此显示可读提示，不黑屏。 */
final class UnsupportedHevcException extends Exception {
    UnsupportedHevcException(String message) {
        super(message);
    }

    UnsupportedHevcException(String message, Throwable cause) {
        super(message, cause);
    }
}
