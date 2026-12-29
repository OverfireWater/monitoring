package com.p2p.pppp_api;

/**
 * 厂商 libPPCS_API.so 的 JNI 声明（与 so 里的 Java_com_p2p_pppp_1api_PPCS_1APIs_* 符号一一对应）。
 * 只取本桥接用到的子集，签名照 22 号取证结论。
 */
public final class PPCS_APIs {
    static {
        System.loadLibrary("PPCS_API");
    }

    private PPCS_APIs() {}

    public static native int PPCS_Initialize(byte[] initParams);

    public static native int PPCS_DeInitialize();

    public static native int PPCS_ConnectByServer(String did, byte connectMode, int timeoutSec, String initKey);

    public static native int PPCS_Connect(String did, byte connectMode, int timeoutSec);

    public static native int PPCS_Close(int session);

    public static native int PPCS_ForceClose(int session);

    public static native int PPCS_Write(int session, byte channel, byte[] buf, int len);

    public static native int PPCS_Read(int session, byte channel, byte[] buf, int[] lenInOut, int timeoutMs);

    public static native int PPCS_PktSend(int session, byte channel, byte[] buf, int len);

    public static native int PPCS_PktRecv(int session, byte channel, byte[] buf, int[] lenInOut, int timeoutMs);

    public static native String PPCS_GetAPIInformation();

    public static native int PPCS_LoginStatus_Check(byte[] status);
}
