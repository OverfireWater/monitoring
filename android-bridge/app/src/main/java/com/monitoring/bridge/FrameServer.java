package com.monitoring.bridge;

import android.util.Log;

import java.io.DataOutputStream;
import java.io.IOException;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.Set;
import java.util.concurrent.CopyOnWriteArraySet;

/**
 * 最小 TCP 帧服务器：给本机/局域网的后端喂 H.264 Annex-B 与状态。
 * 帧格式：4B 大端长度 | 1B 类型 | 载荷。类型 1=视频（8B pts + data），2=状态(JSON)，3=命令(JSON)。
 */
final class FrameServer {
    static final int T_VIDEO = 1;
    static final int T_STATUS = 2;
    static final int T_CMD = 3;
    static final int T_PLAYBACK = 4;

    interface CommandSink {
        void onCommand(String json);
    }

    private final Set<Socket> clients = new CopyOnWriteArraySet<>();
    private final CommandSink sink;
    private final int port;
    private ServerSocket server;
    private volatile boolean running = true;
    private volatile String lastStatus = "";

    FrameServer(int port, CommandSink sink) {
        this.port = port;
        this.sink = sink;
    }

    void start() throws IOException {
        server = new ServerSocket(port);
        Thread t = new Thread(this::acceptLoop, "frame-accept");
        t.setDaemon(true);
        t.start();
    }

    private void acceptLoop() {
        while (running) {
            try {
                Socket s = server.accept();
                s.setTcpNoDelay(true);
                clients.add(s);
                Log.i("BridgeServer", "accepted client, lastStatus=" + lastStatus);
                String st = lastStatus;
                if (!st.isEmpty()) {
                    byte[] b = st.getBytes(StandardCharsets.UTF_8);
                    sendTo(s, T_STATUS, b);
                }
                Thread r = new Thread(() -> readLoop(s), "frame-read");
                r.setDaemon(true);
                r.start();
            } catch (IOException e) {
                if (running) {
                    broadcastStatus("{\"event\":\"accept_error\",\"detail\":\"" + sanitize(e.getMessage()) + "\"}");
                }
                return;
            }
        }
    }

    private static boolean readFully(java.io.InputStream in, byte[] buf, int off, int len) throws IOException {
        int got = 0;
        while (got < len) {
            int n = in.read(buf, off + got, len - got);
            if (n < 0) {
                return false;
            }
            got += n;
        }
        return true;
    }

    private void readLoop(Socket s) {
        byte[] head = new byte[5];
        try {
            java.io.InputStream in = s.getInputStream();
            while (running && !s.isClosed()) {
                if (!readFully(in, head, 0, 5)) {
                    break;
                }
                int len = ((head[0] & 0xFF) << 24) | ((head[1] & 0xFF) << 16) | ((head[2] & 0xFF) << 8) | (head[3] & 0xFF);
                if (len <= 0 || len > 65536) {
                    break;
                }
                byte[] payload = new byte[len];
                if (!readFully(in, payload, 0, len)) {
                    break;
                }
                if ((head[4] & 0xFF) == T_CMD) {
                    Log.i("BridgeServer", "cmd " + new String(payload, StandardCharsets.UTF_8));
                    sink.onCommand(new String(payload, StandardCharsets.UTF_8));
                }
            }
        } catch (IOException ignored) {
            // 客户端断开属于正常路径
        } finally {
            clients.remove(s);
            try {
                s.close();
            } catch (IOException ignored) {
            }
        }
    }

    synchronized void send(int type, byte[] payload, int off, int len) {
        for (Socket s : clients) {
            try {
                DataOutputStream out = new DataOutputStream(s.getOutputStream());
                out.writeInt(len);
                out.writeByte(type);
                out.write(payload, off, len);
                out.flush();
            } catch (IOException e) {
                clients.remove(s);
                try {
                    s.close();
                } catch (IOException ignored) {
                }
            }
        }
    }

    void sendVideo(byte[] annexB, int off, int len, long ptsMs) {
        byte[] buf = new byte[len + 8];
        java.nio.ByteBuffer.wrap(buf).putLong(ptsMs);
        System.arraycopy(annexB, off, buf, 8, len);
        send(T_VIDEO, buf, 0, buf.length);
    }

    /** 回放帧（与实时同一封装，类型 4，便于下游区分）。 */
    void sendPlayback(byte[] annexB, int off, int len, long ptsMs) {
        byte[] buf = new byte[len + 8];
        java.nio.ByteBuffer.wrap(buf).putLong(ptsMs);
        System.arraycopy(annexB, off, buf, 8, len);
        send(T_PLAYBACK, buf, 0, buf.length);
    }

    void broadcastStatus(String json) {
        lastStatus = json;
        byte[] b = json.getBytes(StandardCharsets.UTF_8);
        send(T_STATUS, b, 0, b.length);
    }

    private void sendTo(Socket s, int type, byte[] payload) {
        try {
            DataOutputStream out = new DataOutputStream(s.getOutputStream());
            out.writeInt(payload.length);
            out.writeByte(type);
            out.write(payload);
            out.flush();
        } catch (IOException e) {
            clients.remove(s);
        }
    }

    int clientCount() {
        return clients.size();
    }

    void stop() {
        running = false;
        try {
            if (server != null) {
                server.close();
            }
        } catch (IOException ignored) {
        }
        for (Socket s : clients) {
            try {
                s.close();
            } catch (IOException ignored) {
            }
        }
        clients.clear();
    }

    private static String sanitize(String s) {
        return s == null ? "" : s.replace("\"", "'");
    }
}
