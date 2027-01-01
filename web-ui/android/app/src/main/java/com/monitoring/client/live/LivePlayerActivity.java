package com.monitoring.client.live;

import android.app.Activity;
import android.Manifest;
import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.pm.ActivityInfo;
import android.content.pm.PackageManager;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.media.AudioFormat;
import android.media.AudioRecord;
import android.media.MediaScannerConnection;
import android.media.MediaRecorder;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Environment;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.provider.MediaStore;
import android.text.SpannableString;
import android.text.Spanned;
import android.text.TextUtils;
import android.text.style.ForegroundColorSpan;
import android.text.style.StyleSpan;
import android.util.Log;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.PixelCopy;
import android.view.Surface;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.View;
import android.view.WindowManager;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.monitoring.client.BuildConfig;
import com.monitoring.client.R;
import com.monitoring.client.system.SystemBars;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.function.Consumer;

/**
 * 原生实时播放页（v2.1）：PPCS 直连（PpcsSession）→ MediaCodec 解 HEVC（HevcDecoder）→ SurfaceView。
 * 全屏黑底，所有控件代码创建；视频始终占满底层，云台面板覆盖在视频上、不缩视频。
 * 顶部返回 + 设备名 + 主视角标 + 实时胶囊；右上副摄列表（多通道）；底部 metrics + dock（云台/横屏/重连）。
 * 云台面板：× 云台 + 横屏/竖屏；216dp 圆盘四向热区、速度 1..5、变焦视觉、方向/校准。
 * 横竖屏：因为 manifest 声明了 configChanges，Activity 不重建，自己在 onConfigurationChanged 重排覆盖层。
 */
public class LivePlayerActivity extends Activity implements PpcsSession.Listener {
    private static final String TAG = "LiveNative";
    private static final String NO_HEVC_TEXT = "本机不支持 HEVC 硬解，请换一台手机";
    private static final int PTZ_SPEED = 3; // 默认速度；实际发送用 ptzSpeed 字段
    private static final int PTZ_COLOR_NORMAL = 0xFF333333;
    private static final int PTZ_COLOR_SELECTED = 0xFF2275FF;
    /** 变焦长按连发间隔（原版 CountTime 为 1s，此处取更跟手的 400ms，见报告推断项）。 */
    private static final long ZOOM_REPEAT_MS = 400L;

    // 云台方向翻转本地保存（原版 DeviceInfoSp：按 did 存两个开关）。
    private static final String PREF_PTZ = "ptz_prefs";
    private static final String KEY_LR_MIRROR = "ptz_lr_mirror";
    private static final String KEY_UD_MIRROR = "ptz_ud_mirror";

    // v2.1 视觉 tokens
    private static final int ACCENT = 0xFF0A6CFF;
    private static final int WHITE = 0xFFFFFFFF;
    private static final int TEXT_SECONDARY = 0xFFDFE5EE;
    private static final int INK = 0xFF0B0D12;

    static final String EXTRA_DID = "did";
    static final String EXTRA_PWD = "pwd";
    static final String EXTRA_ALIAS = "alias";
    static final String EXTRA_CAN_PTZ = "canPtz";
    /** 多镜头：通道总数（含当前主通道），默认 1。 */
    static final String EXTRA_CHANNEL_COUNT = "channelCount";
    /** 管理端设备 ID（用于首帧缩略图文件名）；0 表示不缓存。 */
    static final String EXTRA_DEVICE_ID = "deviceId";
    /** 后端 /api/v1/devices 下发的 devType（机型门控用），缺省为空串。 */
    static final String EXTRA_DEV_TYPE = "devType";
    /** 测试入口：为 true 时不连设备、不解码，直接显示无 HEVC 硬解提示。 */
    static final String EXTRA_FORCE_NO_HEVC = "forceNoHevc";
    /** 测试入口（仅供测试）：跳过 AOV 门控显示「校准」，用于在非 AOV 设备上走通 4110→4108。 */
    static final String EXTRA_FORCE_AOV = "forceAov";
    /** 测试入口（仅供测试）：强制 zoomSupported=true，用于发送 33218 SET 观察设备应答。 */
    static final String EXTRA_FORCE_ZOOM_PROTOCOL = "forceZoomProtocol";

    private static volatile LivePlayerActivity current;
    private static volatile PpcsSession activeSession;

    private FrameLayout root;
    /** 最外层：内容层 root + 自绘弹层 modalHost + 轻提示 toastHost。 */
    private FrameLayout modalHost;
    private FrameLayout toastHost;
    private View currentSheet;
    private View calibrationModal;
    private View toastView;
    private SurfaceView surfaceView;
    private TextView statusView;
    private View ptzEntry;
    private TextView metricsView;
    private ImageView[] ptzDirs = new ImageView[0];
    private TextView[] speedViews = new TextView[0];
    private volatile Surface surface;
    private volatile HevcDecoder decoder;
    private volatile PpcsSession session;

    private String did;
    private String pwd;
    private String alias;
    private String devType = "";
    private boolean canPtz;
    private boolean forceNoHevc;
    private boolean forceAov;
    private boolean forceZoomProtocol;
    private boolean resumed;
    private volatile boolean closed;
    private volatile boolean unsupportedShown;
    private volatile boolean unsupportedFlag;
    private volatile boolean firstFrameLogged;
    private volatile long startAtMs;
    private int deviceId;
    private boolean thumbCaptured;
    private volatile long firstFrameElapsedMs = -1;
    private boolean errorScheduled;
    private String exitReason;

    // 布局状态（横竖屏 / 云台面板 / 多通道）
    private boolean landscape;
    private boolean ptzPanelOpen;
    private boolean ptzEnabled;
    private volatile boolean streaming;
    private int ptzSpeed = PTZ_SPEED;
    private int channelCount = 1;
    private int channel = 0;
    /** 假三目（devType 28/29/30/32/87/88）：三画面但只有两路码流，第 3 画面镜像 CH5（原版 FakeThree 语义）。 */
    private boolean fakeThree;
    private String currentStatus = "";

    // 详情页（图二/图三）：清晰度、放大（横屏全屏）、展开画面多面板
    private static final int DETAIL_BG = 0xFFF5F6F8;
    private static final String[] QUALITY_LABELS = {"超高清", "高清", "标清", "流畅"};
    /** 默认清晰度 = 超高清（STREAM_ULTRA=0，用户指定）。 */
    private int quality = 0;
    private boolean expanded;
    private TextView qualityView;
    private TextView tsView;
    private final List<Panel> panels = new ArrayList<>();
    private volatile long bytesInWindow;
    private volatile int kbpsValue;

    // 操作行（图二）：录像 / 截图 / 对讲 / 声音 / 云台 / 更多
    private TextView recordBtn;
    private TextView talkBtn;
    private TextView soundBtn;
    private StreamRecorder recorder;
    private boolean recording;
    private AudioPlayer audioPlayer;
    private boolean soundOn;
    private AudioRecord audioRecord;
    private Thread talkThread;
    private volatile boolean talking;
    private static final int REQ_RECORD_AUDIO = 1001;
    private static final int REQ_SAVE_MEDIA = 1002;
    private boolean pendingSnapshot;
    private boolean pendingRecordStart;
    /** 对讲采样：8kHz 单声道 PCM16 → G711A（原版 Talk 帧 VFrameType=82）。 */
    private static final int TALK_RATE = 8000;
    private static final int TALK_FRAME_SAMPLES = 320;

    /** 展开画面的一路面板：一路解码器 + 自己 SurfaceView（图三）。 */
    private static final class Panel {
        final int index;
        final int ch;
        SurfaceView sv;
        volatile HevcDecoder decoder;
        TextView ts;
        TextView zoomLabel;
        TextView ph;
        int zoomNum;
        boolean firstFrame;

        Panel(int index, int ch) {
            this.index = index;
            this.ch = ch;
        }
    }

    // 变焦（原版 i_scale 本地数字缩放始终可用；设备协议 i_zoom 仅在 GET 有响应时叠加）：
    // currentZoomNum 0 即 1.0×，每档 0.25×。
    private TextView zoomValueView;
    private TextView zoomMinusView;
    private TextView zoomPlusView;
    private int currentZoomNum = 0;
    private int maxZoomNum = 0;
    private int zoomVideoChn = 0;
    private boolean zoomSupported = false;
    /** 云台通道信息（4113）：每项 videoChn + ptzChn[8]，null 表示尚未收到。 */
    private volatile List<PtzInfoEntry> ptzInfoList;
    private boolean[] ptzDirAllowed = {true, true, true, true};

    private static final class PtzInfoEntry {
        final int videoChn;
        final byte[] ptzChn;

        PtzInfoEntry(int videoChn, byte[] ptzChn) {
            this.videoChn = videoChn;
            this.ptzChn = ptzChn;
        }
    }
    /** 本地数字缩放上限（设备无变焦响应时使用；推断值，见报告）。 */
    private static final int LOCAL_MAX_ZOOM_NUM = 4;
    private final Runnable zoomPlusRepeat = new Runnable() {
        @Override
        public void run() {
            if (ptzEnabled && zoomSupported) {
                zoomStep(1);
                handler.postDelayed(this, ZOOM_REPEAT_MS);
            }
        }
    };
    private final Runnable zoomMinusRepeat = new Runnable() {
        @Override
        public void run() {
            if (ptzEnabled && zoomSupported) {
                zoomStep(-1);
                handler.postDelayed(this, ZOOM_REPEAT_MS);
            }
        }
    };

    // 云台方向翻转（本地保存）
    private boolean ptzLeftRightMirror;
    private boolean ptzUpDownMirror;

    // 云台校准（原版仅 AOV 设备显示校准入口；AOV 由工作模式 1537 的 aovFrameSeconds 判定）。
    private TextView calibrationStatusView;
    private volatile boolean calibrating;
    private volatile boolean aovSupported;
    /** 自动校准进度框（原版 AutoCalibrationDialog）：60s 圆环进度 + 成功态文案。 */
    private static final int CALIBRATION_SECONDS = 60;
    private CalibrationRingView calibrationRing;
    private TextView calibrationPercent;
    private TextView calibrationMsg;
    private TextView calibrationCancel;
    private int calibrationSeconds;
    private final Runnable calibrationTicker = new Runnable() {
        @Override
        public void run() {
            if (calibrationModal == null) {
                return;
            }
            calibrationSeconds = Math.min(CALIBRATION_SECONDS, calibrationSeconds + 1);
            if (calibrationRing != null) {
                calibrationRing.setProgress(calibrationSeconds);
            }
            if (calibrationPercent != null) {
                calibrationPercent.setText((calibrationSeconds * 100 / CALIBRATION_SECONDS) + "%");
            }
            if (calibrationSeconds < CALIBRATION_SECONDS) {
                handler.postDelayed(this, 1000);
            }
        }
    };

    // 实时 metrics：onFrame 计数 + 1s 刷新近似 fps
    private volatile int framesInWindow;
    private long fpsWindowStart;
    private int fpsValue;
    private final Handler handler = new Handler(Looper.getMainLooper());

    private final Runnable fpsTicker = new Runnable() {
        @Override
        public void run() {
            if (closed) {
                return;
            }
            long now = SystemClock.elapsedRealtime();
            long dt = now - fpsWindowStart;
            int frames = framesInWindow;
            long bytes = bytesInWindow;
            framesInWindow = 0;
            bytesInWindow = 0;
            fpsWindowStart = now;
            fpsValue = dt > 0 ? Math.round(frames * 1000f / dt) : 0;
            kbpsValue = dt > 0 ? Math.round(bytes * 1000f / dt / 1024f) : 0;
            updateMetrics();
            updateTimestamps();
            if (session != null && resumed && !unsupportedShown) {
                handler.postDelayed(this, 1000);
            }
        }
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        SystemBars.setupEdgeToEdge(this);
        SystemBars.setDark(this, true);

        did = getIntent().getStringExtra(EXTRA_DID);
        pwd = getIntent().getStringExtra(EXTRA_PWD);
        alias = getIntent().getStringExtra(EXTRA_ALIAS);
        devType = getIntent().getStringExtra(EXTRA_DEV_TYPE);
        if (devType == null) {
            devType = "";
        }
        fakeThree = DeviceGates.isFakeThree(devType);
        canPtz = getIntent().getBooleanExtra(EXTRA_CAN_PTZ, false);
        forceNoHevc = getIntent().getBooleanExtra(EXTRA_FORCE_NO_HEVC, false);
        forceAov = getIntent().getBooleanExtra(EXTRA_FORCE_AOV, false);
        forceZoomProtocol = getIntent().getBooleanExtra(EXTRA_FORCE_ZOOM_PROTOCOL, false);
        channelCount = Math.max(1, getIntent().getIntExtra(EXTRA_CHANNEL_COUNT, 1));
        deviceId = getIntent().getIntExtra(EXTRA_DEVICE_ID, 0);
        channel = 0;
        SharedPreferences ptzPrefs = getSharedPreferences(PREF_PTZ, MODE_PRIVATE);
        ptzLeftRightMirror = ptzPrefs.getBoolean(KEY_LR_MIRROR, false);
        ptzUpDownMirror = ptzPrefs.getBoolean(KEY_UD_MIRROR, false);
        if (alias == null || alias.isEmpty()) {
            alias = "实时画面";
        }

        if (forceNoHevc) {
            // 测试入口：验证「无 HEVC 硬解」提示分支（模拟器 / 无硬解机型截图用）
            unsupportedShown = true;
            unsupportedFlag = true;
            exitReason = "no-hevc";
        }

        buildRoot();
        current = this;

        if (forceNoHevc) {
            return;
        }
        if (did == null || did.isEmpty() || pwd == null) {
            onSessionError("缺少设备凭据");
        }
    }

    /** 只建根 + SurfaceView；覆盖层由 rebuildOverlay 按方向/面板/通道状态重建，Surface 不重建。 */
    private void buildRoot() {
        root = new FrameLayout(this);
        root.setBackgroundColor(Color.BLACK);
        SystemBars.applyInsetsPadding(root);

        // 内容层之上挂两个常驻宿主：自绘弹层与轻提示；rebuildOverlay 只清理 root，不会动它们。
        FrameLayout scene = new FrameLayout(this);
        scene.setBackgroundColor(Color.BLACK);
        scene.addView(root, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        modalHost = new FrameLayout(this);
        modalHost.setVisibility(View.GONE);
        scene.addView(modalHost, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        toastHost = new FrameLayout(this);
        toastHost.setClickable(false);
        toastHost.setFocusable(false);
        SystemBars.applyInsetsPadding(toastHost);
        scene.addView(toastHost, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));

        surfaceView = new SurfaceView(this);
        root.addView(surfaceView, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        surfaceView.getHolder().addCallback(new SurfaceHolder.Callback() {
            @Override
            public void surfaceCreated(SurfaceHolder holder) {
                surface = holder.getSurface();
                if (resumed && !forceNoHevc && !unsupportedShown) {
                    startLive();
                }
            }

            @Override
            public void surfaceChanged(SurfaceHolder holder, int format, int width, int height) {
                // 尺寸变化由解码器自行适配 Surface，无需重建
            }

            @Override
            public void surfaceDestroyed(SurfaceHolder holder) {
                surface = null;
                stopPlayback();
            }
        });

        setContentView(scene);
        rebuildOverlay();
        setPtzEnabled(false);
    }

    // ---------------------------------------------------------------- 覆盖层

    /** 移除除 SurfaceView 外的覆盖层，按当前方向、面板、通道与连接状态重建。 */
    private void rebuildOverlay() {
        if (root == null || surfaceView == null) {
            return;
        }
        landscape = getResources().getConfiguration().orientation == Configuration.ORIENTATION_LANDSCAPE;
        releasePanels();
        for (int i = root.getChildCount() - 1; i >= 0; i--) {
            View child = root.getChildAt(i);
            if (child != surfaceView) {
                root.removeViewAt(i);
            }
        }
        ptzEntry = null;
        metricsView = null;
        statusView = null;
        qualityView = null;
        tsView = null;
        recordBtn = null;
        talkBtn = null;
        soundBtn = null;
        ptzDirs = new ImageView[0];
        speedViews = new TextView[0];
        zoomValueView = null;
        zoomMinusView = null;
        zoomPlusView = null;
        calibrationStatusView = null;
        // 正常路径 false；测试入口 forceZoomProtocol 时保持 true（设备无 33221 应答也能发 33218）。
        zoomSupported = forceZoomProtocol;

        if (unsupportedShown) {
            root.setBackgroundColor(Color.BLACK);
            layoutSurfaceFullscreen();
            addTopBar(false);
            addStatus(NO_HEVC_TEXT, true);
            return;
        }
        if (landscape) {
            // 横屏 / 放大：全屏视频 + 覆盖层（原有交互）
            root.setBackgroundColor(Color.BLACK);
            layoutSurfaceFullscreen();
            addTopBar(ptzPanelOpen);
            if (ptzPanelOpen) {
                addPtzPanel();
            } else {
                addLiveBottom();
            }
            addStatus(currentStatus, !firstFrameLogged && currentStatus != null && !currentStatus.isEmpty());
            applyPtzEnabledUi();
            return;
        }
        // 竖屏详情页（图二/图三）：上面是监控区域，下面是对应的监控操作
        root.setBackgroundColor(DETAIL_BG);
        int topH = dp(56);
        int videoH = Math.round(getResources().getDisplayMetrics().widthPixels * 9f / 16f);
        addDetailTopBar(topH);
        if (expanded && channelCount > 1) {
            // 图三：多路面板竖排；主 Surface 压成 1px 保活（不销毁 Surface，避免断流）
            layoutSurface(topH, 1);
            addExpandedPanels(topH);
            addControlRow(0, true);
        } else {
            layoutSurface(topH, videoH);
            addVideoOverlay(topH, videoH);
            addControlRow(topH + videoH, false);
            addOpsRow(topH + videoH + dp(48));
        }
        if (ptzPanelOpen) {
            addPtzPanel();
        }
        addStatus(currentStatus, !firstFrameLogged && currentStatus != null && !currentStatus.isEmpty());
        applyPtzEnabledUi();
    }

    private void releasePanels() {
        for (Panel p : panels) {
            HevcDecoder d = p.decoder;
            p.decoder = null;
            if (d != null) {
                d.release();
            }
            p.sv = null;
            p.ts = null;
            p.zoomLabel = null;
        }
        panels.clear();
    }

    private static int clampQuality(int q) {
        return q < 0 || q >= QUALITY_LABELS.length ? 2 : q;
    }

    /**
     * 镜头序号 → PPCS 读通道：0 主摄=CH2，1=CH5，2=CH6（原版 Connect.readLiveData 多路口径）。
     * 假三目（devType 29 等）第 3 路没有独立码流：原版 sureReadLive2Data 里 mediaInterface_2.addRenderBufferMedia(mediaInterface_3)，
     * 第 3 画面直接渲染 CH5 的同一份解码结果；这里同样把第 3 路映射回 CH5。
     */
    private int ppcsChannelOf(int index) {
        if (index <= 0) {
            return Cmd.CH_LIVE;
        }
        if (index == 1) {
            return 5;
        }
        return fakeThree ? 5 : 6;
    }

    /** 竖屏详情：SurfaceView 放到顶栏下方，16:9 高度。 */
    private void layoutSurface(int topMarginPx, int heightPx) {
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, heightPx, Gravity.TOP);
        lp.topMargin = topMarginPx;
        surfaceView.setLayoutParams(lp);
    }

    private void layoutSurfaceFullscreen() {
        surfaceView.setLayoutParams(new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
    }

    /** 详情页顶栏：返回 + 别名 + 实时胶囊（浅色底）。 */
    private void addDetailTopBar(int heightPx) {
        LinearLayout bar = new LinearLayout(this);
        bar.setOrientation(LinearLayout.HORIZONTAL);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setPadding(dp(6), 0, dp(12), 0);
        bar.setBackgroundColor(Color.WHITE);
        bar.setClipChildren(false);

        bar.addView(iconButtonTinted(R.drawable.ic_live_back, 24, INK, "返回", this::handleBack));
        TextView name = tv(alias, 20, INK, true);
        name.setSingleLine(true);
        name.setEllipsize(TextUtils.TruncateAt.END);
        name.setMaxWidth(dp(190));
        LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        nlp.leftMargin = dp(4);
        bar.addView(name, nlp);
        if (channelCount > 1) {
            addMainMark(bar);
        }

        View spacer = new View(this);
        bar.addView(spacer, new LinearLayout.LayoutParams(0, 1, 1f));
        TextView setBtn = tv("设置", 14, INK, true);
        setBtn.setPadding(dp(12), dp(6), dp(12), dp(6));
        setBtn.setBackground(porcelain(0xFFF2F5FA, 10));
        softShadow(setBtn, 2);
        setBtn.setContentDescription("设置");
        setBtn.setOnClickListener(v -> showSettingsDialog());
        LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        slp.rightMargin = dp(8);
        bar.addView(setBtn, slp);
        bar.addView(liveChip());
        root.addView(bar, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, heightPx, Gravity.TOP));
    }

    private View iconButtonTinted(int res, int iconSizeDp, int tint, String desc, Runnable onClick) {
        FrameLayout f = new FrameLayout(this);
        f.setLayoutParams(new LinearLayout.LayoutParams(dp(44), dp(44)));
        f.setContentDescription(desc);
        ImageView iv = new ImageView(this);
        iv.setImageResource(res);
        iv.setScaleType(ImageView.ScaleType.FIT_CENTER);
        iv.setColorFilter(tint);
        f.addView(iv, new FrameLayout.LayoutParams(dp(iconSizeDp), dp(iconSizeDp), Gravity.CENTER));
        f.setOnClickListener(v -> onClick.run());
        return f;
    }

    /** 视频区覆盖层：左上「展开画面」、底部中央变焦 − 1x +、右下时间戳（图二/图三）。 */
    private void addVideoOverlay(int top, int videoH) {
        FrameLayout box = new FrameLayout(this);
        FrameLayout.LayoutParams boxLp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, videoH, Gravity.TOP);
        boxLp.topMargin = top;

        if (channelCount > 1) {
            box.addView(expandButton("展开画面", v -> toggleExpanded()), topLeftMargin(dp(10), dp(8)));
        }

        LinearLayout zoom = buildZoomRow();
        FrameLayout.LayoutParams zlp = new FrameLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, dp(36),
                Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        zlp.bottomMargin = dp(8);
        box.addView(zoom, zlp);

        tsView = tv("", 12, 0xCCFFFFFF, false);
        FrameLayout.LayoutParams tlp = new FrameLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT,
                Gravity.BOTTOM | Gravity.END);
        tlp.rightMargin = dp(10);
        tlp.bottomMargin = dp(10);
        box.addView(tsView, tlp);

        root.addView(box, boxLp);
    }

    private FrameLayout.LayoutParams topLeftMargin(int left, int top) {
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT,
                Gravity.TOP | Gravity.START);
        lp.leftMargin = left;
        lp.topMargin = top;
        return lp;
    }

    private TextView expandButton(String label, View.OnClickListener l) {
        TextView b = tv(label, 12, WHITE, true);
        b.setPadding(dp(10), dp(5), dp(10), dp(5));
        b.setBackground(shape(0x66000000, 12, 0, 0));
        b.setOnClickListener(l);
        b.setContentDescription(label);
        return b;
    }

    /** 变焦行：− 1.0× +（本地数字缩放；原版 i_scale 每档 0.25×）。 */
    private LinearLayout buildZoomRow() {
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setBackground(shape(0x66000000, 14, 0, 0));
        row.setPadding(dp(4), 0, dp(4), 0);

        TextView minus = zoomButton("−");
        zoomMinusView = minus;
        bindZoomLongPress(minus, -1);
        row.addView(minus, new LinearLayout.LayoutParams(dp(32), dp(32)));
        TextView val = tv(formatZoom(), 13, WHITE, true);
        val.setGravity(Gravity.CENTER);
        zoomValueView = val;
        row.addView(val, new LinearLayout.LayoutParams(dp(52), dp(32)));
        TextView plus = zoomButton("+");
        zoomPlusView = plus;
        bindZoomLongPress(plus, 1);
        row.addView(plus, new LinearLayout.LayoutParams(dp(32), dp(32)));
        return row;
    }

    /** 视频下方信息条：清晰度（超高清/高清/标清/流畅）+ 码率 + 放大（横屏全屏）。 */
    private void addControlRow(int top, boolean atBottom) {
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(dp(12), 0, dp(12), 0);
        row.setBackgroundColor(DETAIL_BG);
        row.setClipChildren(false);

        qualityView = tv(QUALITY_LABELS[clampQuality(quality)], 14, INK, true);
        qualityView.setPadding(dp(10), dp(5), dp(10), dp(5));
        qualityView.setBackground(porcelain(0xFFFFFFFF, 10));
        softShadow(qualityView, 2);
        qualityView.setOnClickListener(v -> showQualityDialog());
        qualityView.setContentDescription("清晰度");
        row.addView(qualityView);

        View spacer = new View(this);
        row.addView(spacer, new LinearLayout.LayoutParams(0, 1, 1f));

        metricsView = tv("", 13, 0xFF4A5361, false);
        metricsView.setText(buildMetricsText());
        row.addView(metricsView);

        TextView zoomOut = tv("放大", 14, INK, true);
        zoomOut.setPadding(dp(10), dp(5), dp(10), dp(5));
        zoomOut.setBackground(porcelain(0xFFFFFFFF, 10));
        softShadow(zoomOut, 2);
        zoomOut.setOnClickListener(v -> toggleOrientation());
        zoomOut.setContentDescription("放大");
        LinearLayout.LayoutParams zlp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        zlp.leftMargin = dp(8);
        row.addView(zoomOut, zlp);

        FrameLayout.LayoutParams rowLp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, dp(48), atBottom ? Gravity.BOTTOM : Gravity.TOP);
        if (!atBottom) {
            rowLp.topMargin = top;
        }
        root.addView(row, rowLp);
    }

    /**
     * 操作区：3 列 × 2 行卡片（录像 / 截图 / 对讲 / 声音 / 云台 / 更多）。
     * 原 6 个按钮挤一行（宽约 50dp）且无内边距；改为每格 ~104dp 宽、56dp 高，格间 8dp，页边 16dp。
     */
    private void addOpsRow(int top) {
        LinearLayout col = new LinearLayout(this);
        col.setOrientation(LinearLayout.VERTICAL);
        col.setPadding(dp(16), dp(4), dp(16), 0);
        col.setBackgroundColor(DETAIL_BG);
        // 瓷面卡片靠外投影出层次，父容器不能把投影裁掉。
        col.setClipChildren(false);
        col.setClipToPadding(false);

        LinearLayout row1 = new LinearLayout(this);
        row1.setOrientation(LinearLayout.HORIZONTAL);
        row1.setClipChildren(false);
        LinearLayout row2 = new LinearLayout(this);
        row2.setOrientation(LinearLayout.HORIZONTAL);
        row2.setClipChildren(false);

        recordBtn = opButton("录像", R.drawable.ic_op_record, v -> toggleRecord());
        row1.addView(recordBtn, opLp());
        row1.addView(opButton("截图", R.drawable.ic_op_shot, v -> snapshot()), opLp());
        talkBtn = opButton("对讲", R.drawable.ic_op_talk, v -> toggleTalk());
        row1.addView(talkBtn, opLp());

        soundBtn = opButton("声音", R.drawable.ic_op_sound, v -> toggleSound());
        row2.addView(soundBtn, opLp());
        if (ptzEntryVisible()) {
            TextView ptz = opButton("云台", R.drawable.ic_ptz_menu, v -> openPtzPanel());
            ptzEntry = ptz;
            row2.addView(ptz, opLp());
        } else {
            row2.addView(new View(this), opLp());
        }
        row2.addView(opButton("更多", R.drawable.ic_op_more, v -> showMoreDialog()), opLp());

        col.addView(row1, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));
        col.addView(row2, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        FrameLayout.LayoutParams colLp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.TOP);
        colLp.topMargin = top;
        root.addView(col, colLp);
        refreshOpButtons();
    }

    /** 操作格：宽等分、高 74dp、四边留 4dp（相邻格合成 8dp 间距）。 */
    private LinearLayout.LayoutParams opLp() {
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, dp(74), 1f);
        lp.leftMargin = dp(4);
        lp.rightMargin = dp(4);
        lp.topMargin = dp(4);
        lp.bottomMargin = dp(4);
        return lp;
    }

    /** 操作格：瓷石质感底（圆角 16dp），图标 28dp 在上、文字 14sp 在下，上下各 8dp 内边距。 */
    private TextView opButton(String label, int iconRes, View.OnClickListener l) {
        TextView b = tv(label, 14, INK, true);
        b.setGravity(Gravity.CENTER);
        b.setIncludeFontPadding(false);
        b.setCompoundDrawablesWithIntrinsicBounds(0, iconRes, 0, 0);
        b.setCompoundDrawablePadding(dp(6));
        b.setCompoundDrawableTintList(ColorStateList.valueOf(INK));
        b.setPadding(dp(6), dp(8), dp(6), dp(8));
        b.setBackground(porcelain(0xFFFFFFFF, 16));
        softShadow(b, 4);
        b.setContentDescription(label);
        b.setOnClickListener(l);
        return b;
    }

    /** 操作行状态样式：录像/对讲激活变红底白字，声音开启变蓝底白字。 */
    private void refreshOpButtons() {
        styleToggle(recordBtn, recording, 0xFFE53935);
        styleToggle(talkBtn, talking, 0xFFE53935);
        styleToggle(soundBtn, soundOn, ACCENT);
    }

    private void styleToggle(TextView b, boolean on, int color) {
        if (b == null) {
            return;
        }
        b.setTextColor(on ? WHITE : INK);
        b.setCompoundDrawableTintList(ColorStateList.valueOf(on ? WHITE : INK));
        b.setBackground(porcelain(on ? color : 0xFFFFFFFF, 16));
    }

    // ------------------------------------------------------------- 录像 / 截图 / 对讲 / 声音

    /** 录像：把当前视角的 HEVC 流直接封成 MP4（不重编码）。 */
    private void toggleRecord() {
        if (recording) {
            stopRecord(true);
        } else {
            startRecord();
        }
    }

    private void startRecord() {
        if (!StreamRecorder.supported()) {
            toast("本机系统版本不支持录像（需 Android 7.0+）");
            return;
        }
        if (needsLegacyStorage()) {
            pendingRecordStart = true;
            requestPermissions(new String[] {Manifest.permission.WRITE_EXTERNAL_STORAGE}, REQ_SAVE_MEDIA);
            return;
        }
        if (recorder != null) {
            recorder.stop();
            recorder = null;
        }
        File dir = getExternalFilesDir(Environment.DIRECTORY_MOVIES);
        if (dir == null) {
            dir = getFilesDir();
        }
        if (!dir.exists() && !dir.mkdirs()) {
            toast("录像目录不可用");
            return;
        }
        File out = new File(dir, "monitoring-" + stamp() + ".mp4");
        HevcDecoder d = decoder;
        recorder = new StreamRecorder(out, d != null ? d.getWidth() : 0, d != null ? d.getHeight() : 0);
        recording = true;
        Log.i(TAG, "record start " + out.getAbsolutePath());
        refreshOpButtons();
    }

    private void stopRecord(boolean toastIt) {
        StreamRecorder r = recorder;
        recorder = null;
        boolean was = recording;
        recording = false;
        refreshOpButtons();
        if (r == null) {
            return;
        }
        r.stop();
        File tmp = r.file();
        Log.i(TAG, "record stopped " + tmp.getAbsolutePath() + " bytes=" + r.bytes());
        publishRecording(tmp, tmp.getName(), toastIt && was);
    }

    /** 把录好的 MP4 搬进系统相册（Movies/Monitoring），成功后删掉应用私有临时文件。 */
    private void publishRecording(File tmp, String name, boolean announce) {
        final Context app = getApplicationContext();
        new Thread(() -> {
            String saved;
            try {
                saved = saveVideoToGallery(app, tmp, name);
            } catch (Exception e) {
                Log.w(TAG, "record save failed: " + e);
                saved = null;
            }
            if (saved == null) {
                postToast(announce, "录像保存失败");
                return;
            }
            if (!tmp.delete()) {
                Log.w(TAG, "record temp delete failed " + tmp.getAbsolutePath());
            }
            Log.i(TAG, "record saved " + saved);
            postToast(announce, "录像已保存到相册：" + name);
        }, "record-save").start();
    }

    private void postToast(boolean show, String msg) {
        if (show) {
            handler.post(() -> toast(msg));
        }
    }

    /** 写入系统媒体库（相册可见）：API 29+ 走 MediaStore 无需权限；更早写公共目录并通知媒体扫描。 */
    private static String saveVideoToGallery(Context ctx, File src, String name) throws IOException {
        ContentResolver resolver = ctx.getContentResolver();
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            ContentValues v = new ContentValues();
            v.put(MediaStore.Video.Media.DISPLAY_NAME, name);
            v.put(MediaStore.Video.Media.MIME_TYPE, "video/mp4");
            v.put(MediaStore.Video.Media.RELATIVE_PATH, Environment.DIRECTORY_MOVIES + "/Monitoring");
            v.put(MediaStore.Video.Media.IS_PENDING, 1);
            Uri uri = resolver.insert(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, v);
            if (uri == null) {
                throw new IOException("MediaStore insert returned null");
            }
            try {
                try (InputStream in = new FileInputStream(src);
                     OutputStream os = resolver.openOutputStream(uri)) {
                    if (os == null) {
                        throw new IOException("openOutputStream returned null");
                    }
                    copyStream(in, os);
                }
                ContentValues done = new ContentValues();
                done.put(MediaStore.Video.Media.IS_PENDING, 0);
                resolver.update(uri, done, null, null);
                return uri.toString();
            } catch (IOException e) {
                resolver.delete(uri, null, null);
                throw e;
            }
        }
        File dir = new File(
                Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_MOVIES), "Monitoring");
        if (!dir.exists() && !dir.mkdirs()) {
            throw new IOException("mkdirs failed " + dir);
        }
        File out = new File(dir, name);
        try (InputStream in = new FileInputStream(src); OutputStream os = new FileOutputStream(out)) {
            copyStream(in, os);
        }
        MediaScannerConnection.scanFile(ctx, new String[] {out.getAbsolutePath()},
                new String[] {"video/mp4"}, null);
        return out.getAbsolutePath();
    }

    private static void copyStream(InputStream in, OutputStream out) throws IOException {
        byte[] buf = new byte[64 * 1024];
        int n;
        while ((n = in.read(buf)) > 0) {
            out.write(buf, 0, n);
        }
    }

    private String stamp() {
        return new SimpleDateFormat("yyyyMMdd-HHmmss", Locale.US).format(new Date());
    }

    /** 截图：PixelCopy 取当前 Surface 帧，存到系统相册（Pictures/Monitoring）。 */
    private void snapshot() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.N) {
            toast("本机系统版本不支持截图（需 Android 7.0+）");
            return;
        }
        if (needsLegacyStorage()) {
            pendingSnapshot = true;
            requestPermissions(new String[] {Manifest.permission.WRITE_EXTERNAL_STORAGE}, REQ_SAVE_MEDIA);
            return;
        }
        if (surfaceView == null || surfaceView.getWidth() <= 0 || surfaceView.getHeight() <= 0) {
            toast("画面还没准备好");
            return;
        }
        try {
            Bitmap shot = Bitmap.createBitmap(surfaceView.getWidth(), surfaceView.getHeight(),
                    Bitmap.Config.ARGB_8888);
            PixelCopy.request(surfaceView, shot, result -> {
                if (result != PixelCopy.SUCCESS) {
                    toast("截图失败");
                    return;
                }
                saveSnapshot(shot);
            }, handler);
        } catch (RuntimeException e) {
            Log.w(TAG, "snapshot failed: " + e.getMessage());
            toast("截图失败");
        }
    }

    private void saveSnapshot(Bitmap shot) {
        String name = "monitoring-" + stamp() + ".jpg";
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                ContentValues v = new ContentValues();
                v.put(MediaStore.Images.Media.DISPLAY_NAME, name);
                v.put(MediaStore.Images.Media.MIME_TYPE, "image/jpeg");
                v.put(MediaStore.Images.Media.RELATIVE_PATH,
                        Environment.DIRECTORY_PICTURES + "/Monitoring");
                v.put(MediaStore.Images.Media.IS_PENDING, 1);
                Uri uri = getContentResolver().insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, v);
                if (uri == null) {
                    throw new IOException("MediaStore insert returned null");
                }
                try {
                    try (OutputStream os = getContentResolver().openOutputStream(uri)) {
                        if (os == null || !shot.compress(Bitmap.CompressFormat.JPEG, 92, os)) {
                            throw new IOException("write failed");
                        }
                    }
                    ContentValues done = new ContentValues();
                    done.put(MediaStore.Images.Media.IS_PENDING, 0);
                    getContentResolver().update(uri, done, null, null);
                } catch (IOException e) {
                    getContentResolver().delete(uri, null, null);
                    throw e;
                }
                Log.i(TAG, "snapshot saved " + uri);
            } else {
                File dir = new File(Environment.getExternalStoragePublicDirectory(
                        Environment.DIRECTORY_PICTURES), "Monitoring");
                if (!dir.exists() && !dir.mkdirs()) {
                    throw new IOException("mkdirs failed " + dir);
                }
                File out = new File(dir, name);
                try (FileOutputStream fos = new FileOutputStream(out)) {
                    if (!shot.compress(Bitmap.CompressFormat.JPEG, 92, fos)) {
                        throw new IOException("write failed");
                    }
                }
                MediaScannerConnection.scanFile(this, new String[] {out.getAbsolutePath()},
                        new String[] {"image/jpeg"}, null);
                Log.i(TAG, "snapshot saved " + out.getAbsolutePath());
            }
            toast("截图已保存到相册：" + name);
        } catch (Exception e) {
            Log.w(TAG, "snapshot save failed: " + e);
            toast("截图保存失败");
        }
    }

    /** Android 9 及以下写公共相册目录要 WRITE_EXTERNAL_STORAGE；Android 10+ 走 MediaStore 无需权限。 */
    private boolean needsLegacyStorage() {
        return Build.VERSION.SDK_INT < Build.VERSION_CODES.Q
                && checkSelfPermission(Manifest.permission.WRITE_EXTERNAL_STORAGE)
                        != PackageManager.PERMISSION_GRANTED;
    }

    /** 对讲：AudioRecord 采 8k PCM → G711A → 16B AudioFrame 头 → PPCS CH1；cmd 6/7 起停。 */
    private void toggleTalk() {
        if (talking) {
            stopTalk();
            return;
        }
        if (checkSelfPermission(Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[] {Manifest.permission.RECORD_AUDIO}, REQ_RECORD_AUDIO);
            return;
        }
        startTalk();
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (requestCode == REQ_SAVE_MEDIA) {
            boolean granted = grantResults.length > 0
                    && grantResults[0] == PackageManager.PERMISSION_GRANTED;
            if (granted) {
                if (pendingSnapshot) {
                    snapshot();
                }
                if (pendingRecordStart) {
                    startRecord();
                }
            } else {
                toast("需要存储权限才能保存到相册");
            }
            pendingSnapshot = false;
            pendingRecordStart = false;
            return;
        }
        if (requestCode != REQ_RECORD_AUDIO) {
            return;
        }
        if (grantResults.length > 0 && grantResults[0] == PackageManager.PERMISSION_GRANTED) {
            startTalk();
        } else {
            toast("需要麦克风权限才能对讲");
        }
    }

    private void startTalk() {
        PpcsSession s = session;
        if (s == null) {
            toast("尚未连接");
            return;
        }
        if (talking) {
            return;
        }
        int minBuf = AudioRecord.getMinBufferSize(TALK_RATE,
                AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT);
        try {
            audioRecord = new AudioRecord(MediaRecorder.AudioSource.MIC, TALK_RATE,
                    AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT,
                    Math.max(minBuf, TALK_FRAME_SAMPLES * 2 * 4));
        } catch (RuntimeException e) {
            Log.w(TAG, "talk record init failed: " + e);
            toast("麦克风不可用");
            return;
        }
        if (audioRecord.getState() != AudioRecord.STATE_INITIALIZED) {
            audioRecord.release();
            audioRecord = null;
            toast("麦克风不可用");
            return;
        }
        int ret = s.speakerStart();
        Log.i(TAG, "talk start ret=" + ret);
        talking = true;
        audioRecord.startRecording();
        talkThread = new Thread(this::talkLoop, "live-talk");
        talkThread.setDaemon(true);
        talkThread.start();
        refreshOpButtons();
    }

    private void talkLoop() {
        short[] pcm = new short[TALK_FRAME_SAMPLES];
        long frames = 0;
        while (talking) {
            AudioRecord r = audioRecord;
            PpcsSession s = session;
            if (r == null || s == null) {
                return;
            }
            int n = r.read(pcm, 0, pcm.length);
            if (n <= 0) {
                continue;
            }
            byte[] g711 = AudioPlayer.encodeAlaw(pcm, n);
            int ret = s.writeTalk(Cmd.talkFrame(g711, n));
            frames++;
            if (frames % 25 == 1) {
                Log.i(TAG, "talk frames=" + frames + " ret=" + ret + " len=" + n);
            }
        }
    }

    private void stopTalk() {
        if (!talking) {
            return;
        }
        talking = false;
        Thread t = talkThread;
        talkThread = null;
        if (t != null) {
            t.interrupt();
        }
        AudioRecord r = audioRecord;
        audioRecord = null;
        if (r != null) {
            try {
                r.stop();
            } catch (RuntimeException e) {
                Log.w(TAG, "talk stop: " + e.getMessage());
            }
            try {
                r.release();
            } catch (RuntimeException e) {
                Log.w(TAG, "talk release: " + e.getMessage());
            }
        }
        PpcsSession s = session;
        if (s != null) {
            int ret = s.speakerStop();
            Log.i(TAG, "talk stop ret=" + ret);
        }
        refreshOpButtons();
    }

    private void toggleSound() {
        if (soundOn) {
            stopSound();
            return;
        }
        PpcsSession s = session;
        if (s == null) {
            toast("尚未连接");
            return;
        }
        if (audioPlayer == null) {
            audioPlayer = new AudioPlayer();
        }
        audioPlayer.start();
        soundOn = true;
        // 原版 startLiveAudio：IOCTRL_AUDIO START（cmd 4，通道 0）；不发这条设备不会推音频帧。
        int ret = s.audioStart();
        Log.i(TAG, "audio start ret=" + ret);
        refreshOpButtons();
    }

    private void stopSound() {
        boolean was = soundOn;
        soundOn = false;
        AudioPlayer p = audioPlayer;
        audioPlayer = null;
        if (p != null) {
            p.stop();
        }
        if (was) {
            PpcsSession s = session;
            if (s != null) {
                int ret = s.audioStop();
                Log.i(TAG, "audio stop ret=" + ret);
            }
        }
        refreshOpButtons();
    }

    // ------------------------------------------------------------- 更多 / 设置

    private void showMoreDialog() {
        List<String> items = new ArrayList<>();
        List<Runnable> actions = new ArrayList<>();
        if (channelCount > 1) {
            items.add("视角");
            actions.add(this::showChannelDialog);
        }
        items.add("清晰度");
        actions.add(this::showQualityDialog);
        items.add("重连");
        actions.add(this::reconnectLive);
        items.add("云台方向翻转");
        actions.add(this::openDirectionDialog);
        if (calibrationVisible()) {
            items.add("云台校准");
            actions.add(this::startCalibration);
        }
        items.add("设备信息");
        actions.add(this::showDeviceInfoDialog);
        showMenuSheet("更多", items, actions);
    }

    private void showSettingsDialog() {
        List<String> items = new ArrayList<>();
        List<Runnable> actions = new ArrayList<>();
        items.add("设备信息");
        actions.add(this::showDeviceInfoDialog);
        items.add("清晰度");
        actions.add(this::showQualityDialog);
        items.add("云台方向翻转");
        actions.add(this::openDirectionDialog);
        if (calibrationVisible()) {
            items.add("云台校准");
            actions.add(this::startCalibration);
        }
        showMenuSheet("设置", items, actions);
    }

    private void showDeviceInfoDialog() {
        String didMask = did == null ? "" : (did.length() <= 8
                ? did : did.substring(0, 4) + "****" + did.substring(did.length() - 4));
        LinearLayout body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        body.setPadding(0, dp(2), 0, dp(4));
        addInfoRow(body, "别名", alias);
        addInfoRow(body, "设备号", didMask);
        addInfoRow(body, "设备类型", devType);
        addInfoRow(body, "镜头数", String.valueOf(channelCount));
        addInfoRow(body, "清晰度", QUALITY_LABELS[clampQuality(quality)]);
        addInfoRow(body, "版本", BuildConfig.VERSION_NAME);
        showBottomSheet("设备信息", body, "知道了", this::dismissSheet);
    }

    /** 清晰度弹窗：0 超高清 / 1 高清 / 2 标清 / 3 流畅（SDK StreamResolution）。 */
    private void showQualityDialog() {
        showBottomSheet("清晰度",
                buildChoiceBody(QUALITY_LABELS, clampQuality(quality), which -> {
                    if (which != quality) {
                        applyQuality(which);
                    }
                }), null, null);
    }

    private void applyQuality(int q) {
        // 清晰度切换会重起流，录制中的文件先收尾（分辨率变了同一轨道写不了）
        stopRecord(false);
        quality = clampQuality(q);
        if (qualityView != null) {
            qualityView.setText(QUALITY_LABELS[quality]);
        }
        Log.i(TAG, "quality=" + quality);
        PpcsSession s = session;
        if (s != null) {
            s.setResolution(quality);
            s.restartLive();
        }
    }

    /** 视角弹窗：主摄 / 副摄 2..（多镜头设备）。 */
    private void showChannelDialog() {
        String[] items = new String[channelCount];
        items[0] = "主摄";
        for (int i = 1; i < channelCount; i++) {
            items[i] = "副摄 " + (i + 1);
        }
        showBottomSheet("视角", buildChoiceBody(items, channel, this::switchView), null, null);
    }

    /** 展开/收起画面（图三 ↔ 图二）：多路面板竖排，每路独立变焦与时间戳。 */
    private void toggleExpanded() {
        if (channelCount <= 1) {
            return;
        }
        expanded = !expanded;
        Log.i(TAG, "expanded=" + expanded);
        rebuildOverlay();
    }

    /** 图三：多路面板竖排，每路独立 Surface/解码器/变焦/时间戳，左上「收起画面」。 */
    private void addExpandedPanels(int top) {
        LinearLayout col = new LinearLayout(this);
        col.setOrientation(LinearLayout.VERTICAL);
        col.setBackgroundColor(Color.BLACK);

        int n = Math.max(1, channelCount);
        for (int i = 0; i < n; i++) {
            Panel p = new Panel(i, ppcsChannelOf(i));
            FrameLayout box = new FrameLayout(this);
            box.setBackgroundColor(Color.BLACK);

            SurfaceView sv = new SurfaceView(this);
            p.sv = sv;
            box.addView(sv, new FrameLayout.LayoutParams(
                    FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
            sv.getHolder().addCallback(new SurfaceHolder.Callback() {
                @Override
                public void surfaceCreated(SurfaceHolder holder) {
                    p.decoder = new HevcDecoder(holder.getSurface());
                    Log.i(TAG, "panel " + p.index + " surface ready ch=" + p.ch);
                }

                @Override
                public void surfaceChanged(SurfaceHolder holder, int format, int width, int height) {
                }

                @Override
                public void surfaceDestroyed(SurfaceHolder holder) {
                    HevcDecoder d = p.decoder;
                    p.decoder = null;
                    if (d != null) {
                        d.release();
                    }
                }
            });

            p.ts = tv("", 11, 0xCCFFFFFF, false);
            FrameLayout.LayoutParams tlp = new FrameLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT,
                    Gravity.BOTTOM | Gravity.END);
            tlp.rightMargin = dp(10);
            tlp.bottomMargin = dp(8);
            box.addView(p.ts, tlp);

            p.ph = tv("连接中…", 13, 0x99FFFFFF, false);
            p.ph.setGravity(Gravity.CENTER);
            box.addView(p.ph, new FrameLayout.LayoutParams(
                    FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
            // 5s 内没帧就明确告诉这路没有画面（实测 CH6 无流）
            final Panel fp = p;
            handler.postDelayed(() -> {
                if (!fp.firstFrame && fp.ph != null && !closed) {
                    fp.ph.setText("该通道暂无画面");
                }
            }, 5000);

            FrameLayout.LayoutParams zlp = new FrameLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, dp(36),
                    Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
            zlp.bottomMargin = dp(4);
            box.addView(buildPanelZoom(p), zlp);

            if (i == 0) {
                box.addView(expandButton("收起画面", v -> toggleExpanded()), topLeftMargin(dp(10), dp(8)));
            }
            col.addView(box, new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f));
            panels.add(p);
        }

        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT, Gravity.TOP);
        lp.topMargin = top;
        lp.bottomMargin = dp(48);
        root.addView(col, lp);
    }

    private LinearLayout buildPanelZoom(Panel p) {
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setBackground(shape(0x66000000, 14, 0, 0));
        row.setPadding(dp(4), 0, dp(4), 0);

        TextView minus = zoomButton("−");
        minus.setOnClickListener(v -> panelZoom(p, -1));
        row.addView(minus, new LinearLayout.LayoutParams(dp(30), dp(30)));
        TextView val = tv("1.0×", 12, WHITE, true);
        val.setGravity(Gravity.CENTER);
        p.zoomLabel = val;
        row.addView(val, new LinearLayout.LayoutParams(dp(50), dp(30)));
        TextView plus = zoomButton("+");
        plus.setOnClickListener(v -> panelZoom(p, 1));
        row.addView(plus, new LinearLayout.LayoutParams(dp(30), dp(30)));
        return row;
    }

    /** 单面板本地缩放：缩放自己的 SurfaceView（每档 0.25×，上限与单画面一致）。 */
    private void panelZoom(Panel p, int delta) {
        int next = Math.max(0, Math.min(LOCAL_MAX_ZOOM_NUM, p.zoomNum + delta));
        if (next == p.zoomNum) {
            return;
        }
        p.zoomNum = next;
        float scale = 1.0f + p.zoomNum * 0.25f;
        if (p.sv != null) {
            p.sv.setScaleX(scale);
            p.sv.setScaleY(scale);
            p.sv.setPivotX(p.sv.getWidth() / 2f);
            p.sv.setPivotY(p.sv.getHeight() / 2f);
        }
        if (p.zoomLabel != null) {
            p.zoomLabel.setText(String.format(Locale.US, "%.1f×", 1.0f + p.zoomNum * 0.25f));
        }
    }

    /** 顶栏：实时=返回/设备名/主视角/实时；云台=×/云台[/设备名/主视角]/横竖屏；横屏时副摄内联。 */
    private void addTopBar(boolean ptzMode) {
        LinearLayout bar = new LinearLayout(this);
        bar.setOrientation(LinearLayout.HORIZONTAL);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setPadding(dp(6), 0, dp(8), 0);
        bar.setBackground(topScrim());

        if (ptzMode) {
            bar.addView(iconButton(R.drawable.ic_live_close, 24, "关闭云台", this::closePtzPanel));
            TextView title = tv("云台", 22, WHITE, true);
            LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
            tlp.leftMargin = dp(4);
            bar.addView(title, tlp);
            if (landscape) {
                TextView name = tv(alias, 20, WHITE, true);
                name.setSingleLine(true);
                name.setEllipsize(TextUtils.TruncateAt.END);
                name.setMaxWidth(dp(220));
                LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                        LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
                nlp.leftMargin = dp(12);
                bar.addView(name, nlp);
                addMainMark(bar);
            }
        } else {
            bar.addView(iconButton(R.drawable.ic_live_back, 24, "返回", this::handleBack));
            TextView name = tv(alias, landscape ? 20 : 22, WHITE, true);
            name.setSingleLine(true);
            name.setEllipsize(TextUtils.TruncateAt.END);
            name.setMaxWidth(dp(landscape ? 240 : 190));
            LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
            nlp.leftMargin = dp(4);
            bar.addView(name, nlp);
            addMainMark(bar);
        }

        View spacer = new View(this);
        bar.addView(spacer, new LinearLayout.LayoutParams(0, 1, 1f));

        if (landscape && channelCount > 1) {
            View subs = buildSubcamsInline();
            LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
            slp.rightMargin = dp(8);
            bar.addView(subs, slp);
        }
        if (ptzMode) {
            bar.addView(orientationButton(landscape ? "竖屏" : "横屏"));
        } else {
            bar.addView(liveChip());
        }

        int h = landscape ? 52 : (ptzMode ? 56 : 64);
        root.addView(bar, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, dp(h), Gravity.TOP));
    }

    private View iconButton(int res, int iconSizeDp, String desc, Runnable onClick) {
        FrameLayout f = new FrameLayout(this);
        f.setLayoutParams(new LinearLayout.LayoutParams(dp(48), dp(48)));
        f.setContentDescription(desc);
        ImageView iv = new ImageView(this);
        iv.setImageResource(res);
        iv.setScaleType(ImageView.ScaleType.FIT_CENTER);
        iv.setColorFilter(WHITE);
        f.addView(iv, new FrameLayout.LayoutParams(dp(iconSizeDp), dp(iconSizeDp), Gravity.CENTER));
        f.setOnClickListener(v -> onClick.run());
        return f;
    }

    private void addMainMark(LinearLayout bar) {
        TextView mark = tv("主视角", 12, INK, true);
        mark.setBackground(shape(WHITE, 6, 0, 0));
        mark.setPadding(dp(6), dp(3), dp(6), dp(3));
        mark.setIncludeFontPadding(false);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp.leftMargin = dp(8);
        bar.addView(mark, lp);
    }

    private View liveChip() {
        // 浅薄荷底 + 深绿字（深绿实底太沉，改回浅色但保证对比度 ~7:1）。
        TextView chip = tv("● 实时", 13, 0xFF0B6E3F, true);
        chip.setGravity(Gravity.CENTER);
        chip.setIncludeFontPadding(false);
        chip.setBackground(shape(0xFFD9F7E6, 16, 0xFFA9E6C4, 1));
        chip.setPadding(dp(12), 0, dp(12), 0);
        chip.setLayoutParams(new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, dp(30)));
        return chip;
    }

    private View orientationButton(String label) {
        LinearLayout b = new LinearLayout(this);
        b.setOrientation(LinearLayout.HORIZONTAL);
        b.setGravity(Gravity.CENTER);
        b.setBackground(shape(0x59000000, 12, 0x47FFFFFF, 1));
        b.setPadding(dp(10), 0, dp(10), 0);
        ImageView iv = new ImageView(this);
        iv.setImageResource(R.drawable.ic_live_rotate);
        iv.setColorFilter(WHITE);
        b.addView(iv, new LinearLayout.LayoutParams(dp(16), dp(16)));
        TextView t = tv(label, 12, WHITE, true);
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        tlp.leftMargin = dp(5);
        b.addView(t, tlp);
        b.setLayoutParams(new LinearLayout.LayoutParams(dp(84), dp(48)));
        b.setOnClickListener(v -> toggleOrientation());
        b.setContentDescription(label);
        return b;
    }

    // ------------------------------------------------------------- 副摄（多通道）

    private View buildSubcamsInline() {
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        TextView cap = tv("副镜头", 11, 0xB8EBF1EC, false);
        LinearLayout.LayoutParams clp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        clp.rightMargin = dp(5);
        row.addView(cap, clp);
        for (int ch = 0; ch < channelCount; ch++) {
            if (ch == channel) {
                continue;
            }
            View b = buildSubcam(ch, true);
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(dp(62), dp(48));
            lp.leftMargin = dp(5);
            row.addView(b, lp);
        }
        return row;
    }

    /** 副摄块：深色圆角 + 「副」小标 + 切换角标 + 「副摄 N」；点击切主视角。 */
    private View buildSubcam(int ch, boolean compact) {
        FrameLayout f = new FrameLayout(this);
        GradientDrawable bg = new GradientDrawable(
                GradientDrawable.Orientation.TL_BR, new int[] {0xFF2D3B33, 0xFF0A0F0C});
        bg.setCornerRadius(dpF(12));
        bg.setStroke(Math.max(1, Math.round(dpF(1.5f))), 0x80FFFFFF);
        f.setBackground(bg);
        f.setContentDescription("切到副摄 " + (ch + 1));
        f.setOnClickListener(v -> switchView(ch));

        TextView badge = tv("副", compact ? 8 : 9, 0xFFBFE5CC, true);
        badge.setBackground(shape(0x6B000000, 4, 0, 0));
        badge.setPadding(dp(4), dp(1), dp(4), dp(1));
        badge.setIncludeFontPadding(false);
        FrameLayout.LayoutParams blp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT,
                Gravity.TOP | Gravity.START);
        blp.leftMargin = dp(compact ? 3 : 4);
        blp.topMargin = dp(compact ? 2 : 4);
        f.addView(badge, blp);

        ImageView sw = new ImageView(this);
        sw.setImageResource(R.drawable.ic_live_switch);
        sw.setColorFilter(0xD9FFFFFF);
        FrameLayout.LayoutParams slp = new FrameLayout.LayoutParams(
                dp(compact ? 12 : 14), dp(compact ? 12 : 14), Gravity.TOP | Gravity.END);
        slp.rightMargin = dp(compact ? 3 : 4);
        slp.topMargin = dp(compact ? 2 : 3);
        f.addView(sw, slp);

        TextView name = tv("副摄 " + (ch + 1), compact ? 11 : 12, WHITE, true);
        name.setShadowLayer(dpF(2), 0, dpF(1), 0xAA000000);
        FrameLayout.LayoutParams nlp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT,
                Gravity.BOTTOM | Gravity.START);
        nlp.leftMargin = dp(compact ? 4 : 6);
        nlp.bottomMargin = dp(compact ? 2 : 4);
        f.addView(name, nlp);
        return f;
    }

    // ------------------------------------------------------------- 实时底栏

    private void addLiveBottom() {
        LinearLayout col = new LinearLayout(this);
        col.setOrientation(LinearLayout.VERTICAL);
        col.setGravity(Gravity.BOTTOM);
        col.setPadding(dp(14), 0, dp(14), dp(8));
        col.setBackground(bottomScrim());

        metricsView = tv("", 12, 0xCCEFF4F0, false);
        metricsView.setPadding(dp(4), 0, dp(4), dp(12));
        metricsView.setIncludeFontPadding(false);
        metricsView.setText(buildMetricsText());
        col.addView(metricsView, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        LinearLayout dock = new LinearLayout(this);
        dock.setOrientation(LinearLayout.HORIZONTAL);
        dock.setGravity(Gravity.CENTER_VERTICAL);

        if (ptzEntryVisible()) {
            LinearLayout ptzBtn = new LinearLayout(this);
            ptzBtn.setOrientation(LinearLayout.HORIZONTAL);
            ptzBtn.setGravity(Gravity.CENTER);
            ptzBtn.setBackground(shape(ACCENT, 18, 0, 0));
            ImageView pi = new ImageView(this);
            pi.setImageResource(R.drawable.ic_ptz_menu);
            pi.setColorFilter(WHITE);
            ptzBtn.addView(pi, new LinearLayout.LayoutParams(dp(25), dp(25)));
            TextView pt = tv("云台", 16, WHITE, true);
            LinearLayout.LayoutParams ptlp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
            ptlp.leftMargin = dp(9);
            ptzBtn.addView(pt, ptlp);
            ptzBtn.setOnClickListener(v -> openPtzPanel());
            ptzBtn.setContentDescription("云台");
            dock.addView(ptzBtn, new LinearLayout.LayoutParams(0, dp(64), 1f));
            ptzEntry = ptzBtn;
        } else {
            // 无云台能力：不渲染云台入口，方形键靠右
            View spacer = new View(this);
            dock.addView(spacer, new LinearLayout.LayoutParams(0, 1, 1f));
        }

        View orient = dockSquare(R.drawable.ic_live_rotate, landscape ? "竖屏" : "横屏",
                v -> toggleOrientation());
        LinearLayout.LayoutParams olp = new LinearLayout.LayoutParams(dp(64), dp(64));
        olp.leftMargin = dp(8);
        dock.addView(orient, olp);

        View reconnect = dockSquare(R.drawable.ic_live_reconnect, "重连", v -> reconnectLive());
        LinearLayout.LayoutParams rlp = new LinearLayout.LayoutParams(dp(64), dp(64));
        rlp.leftMargin = dp(8);
        dock.addView(reconnect, rlp);

        col.addView(dock, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, dp(64)));
        root.addView(col, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM));
    }

    private View dockSquare(int res, String label, View.OnClickListener listener) {
        LinearLayout b = new LinearLayout(this);
        b.setOrientation(LinearLayout.VERTICAL);
        b.setGravity(Gravity.CENTER);
        b.setBackground(shape(0xB814171C, 18, 0x24FFFFFF, 1));
        ImageView iv = new ImageView(this);
        iv.setImageResource(res);
        iv.setColorFilter(TEXT_SECONDARY);
        b.addView(iv, new LinearLayout.LayoutParams(dp(22), dp(22)));
        TextView t = tv(label, 11, TEXT_SECONDARY, true);
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        tlp.topMargin = dp(3);
        b.addView(t, tlp);
        b.setOnClickListener(listener);
        b.setContentDescription(label);
        return b;
    }

    // ------------------------------------------------------------- 云台面板

    private void addPtzPanel() {
        LinearLayout panel = new LinearLayout(this);
        panel.setOrientation(landscape ? LinearLayout.HORIZONTAL : LinearLayout.VERTICAL);
        panel.setClickable(true);
        panel.setFocusable(true);
        panel.setBackground(landscape ? bottomScrim() : ptzPanelScrim());

        if (landscape) {
            panel.setGravity(Gravity.BOTTOM);
            panel.setPadding(dp(12), 0, dp(12), dp(8));
            panel.addView(buildDisc(false), new LinearLayout.LayoutParams(dp(154), dp(154)));

            LinearLayout mid = new LinearLayout(this);
            mid.setOrientation(LinearLayout.VERTICAL);
            mid.setPadding(dp(13), 0, 0, 0);
            TextView hint = tv("按住移动 · 松手停", 11, 0xFF8F98A6, false);
            LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
            hlp.bottomMargin = dp(2);
            mid.addView(hint, hlp);
            mid.addView(buildCtrlCard(true), new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));
            panel.addView(mid, new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));

            LinearLayout acts = new LinearLayout(this);
            acts.setOrientation(LinearLayout.VERTICAL);
            acts.setPadding(dp(8), 0, 0, 0);
            acts.addView(actionButton("方向", false, v -> openDirectionDialog()),
                    new LinearLayout.LayoutParams(dp(64), dp(48)));
            // 校准入口：AOV（或测试 forceAov）+ 有云台 + 非 shouldHindPtz/telecontrolCar（原版 updateCalibrationVisibility 门控）。
            if (calibrationVisible()) {
                LinearLayout.LayoutParams calLp = new LinearLayout.LayoutParams(dp(64), dp(48));
                calLp.topMargin = dp(5);
                acts.addView(actionButton("校准", true, v -> startCalibration()), calLp);
            }
            panel.addView(acts, new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT));
        } else {
            panel.setPadding(dp(16), dp(10), dp(16), dp(6));
            TextView hint = tv("按住移动 · 松手停", 13, 0xFF8F98A6, false);
            LinearLayout.LayoutParams hlp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
            hlp.leftMargin = dp(2);
            hlp.bottomMargin = dp(6);
            panel.addView(hint, hlp);

            FrameLayout discWrap = new FrameLayout(this);
            discWrap.addView(buildDisc(true), new FrameLayout.LayoutParams(dp(216), dp(216), Gravity.CENTER));
            panel.addView(discWrap, new LinearLayout.LayoutParams(dp(216), dp(216)));
            ((LinearLayout.LayoutParams) discWrap.getLayoutParams()).gravity = Gravity.CENTER_HORIZONTAL;

            LinearLayout.LayoutParams cardLp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
            cardLp.topMargin = dp(8);
            panel.addView(buildCtrlCard(false), cardLp);

            LinearLayout acts = new LinearLayout(this);
            acts.setOrientation(LinearLayout.HORIZONTAL);
            LinearLayout.LayoutParams actsLp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
            actsLp.topMargin = dp(10);
            panel.addView(acts, actsLp);
            acts.addView(actionButton("方向", false, v -> openDirectionDialog()),
                    new LinearLayout.LayoutParams(0, dp(50), 1f));
            if (calibrationVisible()) {
                LinearLayout.LayoutParams calLp = new LinearLayout.LayoutParams(0, dp(50), 1f);
                calLp.leftMargin = dp(8);
                acts.addView(actionButton("校准", true, v -> startCalibration()), calLp);
            }
        }

        if (calibrationVisible()) {
            addCalibrationStatus(panel);
        }

        root.addView(panel, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM));
    }

    /**
     * 圆盘：216dp（竖屏）/154dp（横屏），四向热区复用 makePtzDir 的按下发方向、抬起发 0。
     * 视频仍占满底层，面板只是覆盖在底部。
     */
    private View buildDisc(boolean portrait) {
        FrameLayout disc = new FrameLayout(this);
        GradientDrawable bg = new GradientDrawable(
                GradientDrawable.Orientation.TL_BR, new int[] {0xFF1B1E24, 0xFF101216});
        bg.setShape(GradientDrawable.OVAL);
        bg.setStroke(dp(1), 0xFF2A2E36);
        disc.setBackground(bg);
        // 原版 isMagicCamera 机型：上/下方向不可用，保留左右（顺序与 ptzDirs 一致）。
        boolean magic = DeviceGates.isMagicCamera(devType);
        ptzDirAllowed = new boolean[] {!magic, !magic, true, true};

        int btn = portrait ? 72 : 50;
        int pad = portrait ? 20 : 13;
        ImageView up = makePtzDir(1, 0, btn, pad);
        FrameLayout.LayoutParams upLp = new FrameLayout.LayoutParams(
                dp(btn), dp(btn), Gravity.TOP | Gravity.CENTER_HORIZONTAL);
        upLp.topMargin = dp(2);
        disc.addView(up, upLp);

        ImageView down = makePtzDir(2, 180, btn, pad);
        FrameLayout.LayoutParams downLp = new FrameLayout.LayoutParams(
                dp(btn), dp(btn), Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        downLp.bottomMargin = dp(2);
        disc.addView(down, downLp);

        ImageView left = makePtzDir(3, 270, btn, pad);
        FrameLayout.LayoutParams leftLp = new FrameLayout.LayoutParams(
                dp(btn), dp(btn), Gravity.START | Gravity.CENTER_VERTICAL);
        leftLp.leftMargin = dp(2);
        disc.addView(left, leftLp);

        ImageView right = makePtzDir(6, 90, btn, pad);
        FrameLayout.LayoutParams rightLp = new FrameLayout.LayoutParams(
                dp(btn), dp(btn), Gravity.END | Gravity.CENTER_VERTICAL);
        rightLp.rightMargin = dp(2);
        disc.addView(right, rightLp);

        TextView center = tv(portrait ? "按住\n移动" : "按住移动\n松手停", 11, 0xFF7F8998, false);
        center.setGravity(Gravity.CENTER);
        center.setLineSpacing(0f, 1.1f);
        disc.addView(center, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.CENTER));

        ptzDirs = new ImageView[] {up, down, left, right};
        return disc;
    }

    /** 云台方向热区：ACTION_DOWN 发方向 + 蓝色高亮；ACTION_UP/CANCEL 发 0 + 复原。 */
    private ImageView makePtzDir(int action, int rotation, int sizeDp, int padDp) {
        ImageView iv = new ImageView(this);
        iv.setImageResource(R.drawable.ic_live_arrow);
        iv.setScaleType(ImageView.ScaleType.FIT_CENTER);
        iv.setPadding(dp(padDp), dp(padDp), dp(padDp), dp(padDp));
        iv.setRotation(rotation);
        iv.setColorFilter(0xFFEEF2F7);
        iv.setOnTouchListener((v, event) -> {
            switch (event.getActionMasked()) {
                case MotionEvent.ACTION_DOWN:
                    if (!iv.isEnabled()) {
                        return false;
                    }
                    iv.setSelected(true);
                    iv.setColorFilter(ACCENT);
                    sendPtz(action);
                    return true;
                case MotionEvent.ACTION_UP:
                case MotionEvent.ACTION_CANCEL:
                    if (iv.isSelected()) {
                        iv.setSelected(false);
                        iv.setColorFilter(0xFFEEF2F7);
                        sendPtz(0);
                    }
                    return true;
                default:
                    return true;
            }
        });
        return iv;
    }

    /** 速度 1..5 分段 + 变焦视觉（无协议，仅按钮）。 */
    private View buildCtrlCard(boolean compact) {
        LinearLayout card = new LinearLayout(this);
        card.setOrientation(LinearLayout.VERTICAL);
        card.setBackground(shape(0xF2131519, 16, 0xFF23262D, 1));
        card.setPadding(dp(12), dp(10), dp(12), dp(10));

        LinearLayout row1 = new LinearLayout(this);
        row1.setOrientation(LinearLayout.HORIZONTAL);
        row1.setGravity(Gravity.CENTER_VERTICAL);
        TextView speedLab = tv("速度", 12, 0xFF8791A0, false);
        speedLab.setLayoutParams(new LinearLayout.LayoutParams(dp(34),
                LinearLayout.LayoutParams.WRAP_CONTENT));
        row1.addView(speedLab);

        LinearLayout seg = new LinearLayout(this);
        seg.setOrientation(LinearLayout.HORIZONTAL);
        speedViews = new TextView[5];
        int segH = compact ? 44 : 48;
        for (int i = 1; i <= 5; i++) {
            final int value = i;
            TextView s = tv(String.valueOf(i), 14, 0xFF9AA4B2, true);
            s.setGravity(Gravity.CENTER);
            s.setIncludeFontPadding(false);
            s.setBackground(shape(i == ptzSpeed ? ACCENT : 0xFF0C0E12, 10, 0, 0));
            if (i == ptzSpeed) {
                s.setTextColor(WHITE);
            }
            LinearLayout.LayoutParams slp = new LinearLayout.LayoutParams(0, dp(segH), 1f);
            if (i > 1) {
                slp.leftMargin = dp(3);
            }
            seg.addView(s, slp);
            speedViews[i - 1] = s;
            s.setOnClickListener(v -> {
                ptzSpeed = value;
                refreshSpeedSelection();
            });
        }
        row1.addView(seg, new LinearLayout.LayoutParams(0,
                LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
        card.addView(row1, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        View divider = new View(this);
        divider.setBackgroundColor(0xFF23262D);
        LinearLayout.LayoutParams dlp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, dp(1));
        dlp.topMargin = dp(8);
        dlp.bottomMargin = dp(8);
        card.addView(divider, dlp);

        LinearLayout row2 = new LinearLayout(this);
        row2.setOrientation(LinearLayout.HORIZONTAL);
        row2.setGravity(Gravity.CENTER_VERTICAL);
        TextView zoomLab = tv("变焦", 12, 0xFF8791A0, false);
        zoomLab.setLayoutParams(new LinearLayout.LayoutParams(dp(34),
                LinearLayout.LayoutParams.WRAP_CONTENT));
        row2.addView(zoomLab);

        LinearLayout zoom = new LinearLayout(this);
        zoom.setOrientation(LinearLayout.HORIZONTAL);
        zoom.setGravity(Gravity.CENTER_VERTICAL);
        TextView minus = zoomButton("−");
        zoomMinusView = minus;
        bindZoomLongPress(minus, -1);
        zoom.addView(minus, new LinearLayout.LayoutParams(dp(48), dp(48)));
        TextView val = tv(formatZoom(), 16, 0xFFEEF2F7, true);
        val.setGravity(Gravity.CENTER);
        zoomValueView = val;
        zoom.addView(val, new LinearLayout.LayoutParams(0, dp(48), 1f));
        TextView plus = zoomButton("+");
        zoomPlusView = plus;
        bindZoomLongPress(plus, 1);
        zoom.addView(plus, new LinearLayout.LayoutParams(dp(48), dp(48)));
        row2.addView(zoom, new LinearLayout.LayoutParams(0,
                LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
        card.addView(row2, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));
        return card;
    }

    /** 变焦按钮：按下立即调一次，按住按 ZOOM_REPEAT_MS 连发；抬起停止。 */
    private void bindZoomLongPress(TextView b, int delta) {
        b.setOnTouchListener((v, event) -> {
            switch (event.getActionMasked()) {
                case MotionEvent.ACTION_DOWN:
                    if (!b.isEnabled()) {
                        return false;
                    }
                    zoomStep(delta);
                    handler.removeCallbacks(delta > 0 ? zoomPlusRepeat : zoomMinusRepeat);
                    handler.postDelayed(delta > 0 ? zoomPlusRepeat : zoomMinusRepeat, ZOOM_REPEAT_MS);
                    return true;
                case MotionEvent.ACTION_UP:
                case MotionEvent.ACTION_CANCEL:
                    handler.removeCallbacks(zoomPlusRepeat);
                    handler.removeCallbacks(zoomMinusRepeat);
                    return true;
                default:
                    return true;
            }
        });
    }

    private String formatZoom() {
        return String.format(Locale.US, "%.1f×", 1.0f + currentZoomNum * 0.25f);
    }

    private void refreshZoomLabel() {
        if (zoomValueView != null) {
            zoomValueView.setText(formatZoom());
        }
    }

    private TextView zoomButton(String label) {
        TextView b = tv(label, 20, 0xFFEEF2F7, false);
        b.setGravity(Gravity.CENTER);
        b.setIncludeFontPadding(false);
        b.setBackground(shape(0xFF0C0E12, 10, 0, 0));
        b.setContentDescription("变焦" + label);
        return b;
    }

    private TextView actionButton(String label, boolean primary, View.OnClickListener listener) {
        TextView b = tv(label, 14, primary ? WHITE : 0xFFD7DDE6, true);
        b.setGravity(Gravity.CENTER);
        b.setIncludeFontPadding(false);
        b.setBackground(primary
                ? shape(0xFF101A2E, 14, 0xFF2B3A55, 1)
                : shape(0xFF131519, 14, 0xFF23262D, 1));
        b.setContentDescription(label);
        b.setOnClickListener(listener);
        return b;
    }

    private void refreshSpeedSelection() {
        for (int i = 0; i < speedViews.length; i++) {
            TextView s = speedViews[i];
            boolean on = (i + 1) == ptzSpeed;
            s.setBackground(shape(on ? ACCENT : 0xFF0C0E12, 10, 0, 0));
            s.setTextColor(on ? WHITE : 0xFF9AA4B2);
        }
    }

    // ------------------------------------------------------------- 状态 / 交互

    private void openPtzPanel() {
        if (!ptzEntryVisible() || !ptzEnabled || ptzPanelOpen) {
            return;
        }
        ptzPanelOpen = true;
        rebuildOverlay();
        queryZoom();
    }

    private void closePtzPanel() {
        if (!ptzPanelOpen) {
            return;
        }
        ptzPanelOpen = false;
        rebuildOverlay();
    }

    /** 云台入口与方向键可用性：起流成功后启用；未连接 / 断开时灰掉并收起面板。 */
    private void setPtzEnabled(boolean enabled) {
        if (!ptzEntryVisible()) {
            enabled = false;
        }
        ptzEnabled = enabled;
        if (!enabled && ptzPanelOpen) {
            ptzPanelOpen = false;
            rebuildOverlay();
        }
        applyPtzEnabledUi();
    }

    private void applyPtzEnabledUi() {
        if (ptzEntry != null) {
            ptzEntry.setEnabled(ptzEnabled);
            ptzEntry.setAlpha(ptzEnabled ? 1f : 0.4f);
        }
        for (int i = 0; i < ptzDirs.length; i++) {
            ImageView iv = ptzDirs[i];
            boolean allowed = i >= ptzDirAllowed.length || ptzDirAllowed[i];
            iv.setEnabled(ptzEnabled && allowed);
            iv.setAlpha(allowed ? 1f : 0.3f);
            if (!iv.isEnabled()) {
                iv.setSelected(false);
                iv.setColorFilter(0xFFEEF2F7);
            }
        }
        for (TextView tv : speedViews) {
            tv.setEnabled(ptzEnabled);
        }
        // 变焦行：本地数字缩放始终随云台可用；设备协议在有响应时叠加。
        boolean zoomOn = ptzEnabled;
        if (zoomMinusView != null) {
            zoomMinusView.setEnabled(zoomOn);
        }
        if (zoomPlusView != null) {
            zoomPlusView.setEnabled(zoomOn);
        }
    }

    // ------------------------------------------------------------- 变焦（IOTYPE_USER_ZOOM_INFO_REQ）

    /** 进入面板时查询当前倍率；响应到后由 onCmd 解析。 */
    private void queryZoom() {
        PpcsSession s = session;
        if (s == null || !ptzEnabled) {
            return;
        }
        int ret = s.sendZoomGet();
        Log.i(TAG, "zoom get ret=" + ret);
    }

    /** 变焦步进：本地数字缩放始终生效；设备协议在 zoomSupported（GET 有响应）时叠加发送 setZoomInfo。 */
    private void zoomStep(int delta) {
        // 测试入口 forceZoomProtocol 且设备无 GET 应答时 maxZoomNum=0，用本地上限放行 SET 测试。
        int limit = zoomSupported ? (forceZoomProtocol && maxZoomNum == 0 ? LOCAL_MAX_ZOOM_NUM : maxZoomNum) : LOCAL_MAX_ZOOM_NUM;
        if (delta > 0 && currentZoomNum >= limit) {
            toast("已是最大倍率");
            return;
        }
        if (delta < 0 && currentZoomNum <= 0) {
            toast("已是 1.0×");
            return;
        }
        currentZoomNum += delta;
        applyLocalZoom();
        PpcsSession s = session;
        if (zoomSupported && s != null) {
            int ret = s.sendZoomSet(zoomVideoChn, channel, currentZoomNum, 0);
            Log.i(TAG, "zoom set videoChn=" + zoomVideoChn + " zoomChn=" + channel
                    + " zoomNum=" + currentZoomNum + " ret=" + ret);
        }
        refreshZoomLabel();
    }

    /** 本地数字缩放：缩放 SurfaceView 画面（原版 i_scale 的 addScaleAnimation/cutScaleAnimation 口径，每档 0.25×）。 */
    private void applyLocalZoom() {
        if (surfaceView == null) {
            return;
        }
        float scale = 1.0f + currentZoomNum * 0.25f;
        surfaceView.setScaleX(scale);
        surfaceView.setScaleY(scale);
        surfaceView.setPivotX(surfaceView.getWidth() / 2f);
        surfaceView.setPivotY(surfaceView.getHeight() / 2f);
    }

    private void onZoomGet(byte[] p) {
        if (p == null || p.length < 4) {
            return;
        }
        // 原版构造器 offset 4 = payload[0]（bArr 前 4B 为 cmdType）：count@0，条目起于 payload[4]，每条 36B。
        int count = readIntLE(p, 0);
        if (count <= 0 || count > 8) {
            return;
        }
        int entryOff = 4;
        if (entryOff + 36 > p.length) {
            return;
        }
        zoomVideoChn = readIntLE(p, entryOff);
        int ch = Math.min(channel, 7);
        byte flexed = p[entryOff + 28 + ch];
        byte maxNum = p[entryOff + 12 + ch];
        byte num = p[entryOff + 20 + ch];
        zoomSupported = forceZoomProtocol || flexed > 0;
        if (zoomSupported) {
            currentZoomNum = (num == 1) ? 0 : (num & 0xFF);
            maxZoomNum = ((maxNum & 0xFF) * 2) - 1;
            if (maxZoomNum < 0) {
                maxZoomNum = 0;
            }
            if (currentZoomNum > maxZoomNum) {
                currentZoomNum = maxZoomNum;
            }
            applyLocalZoom();
        } else {
            // 设备不响应变焦协议：本地数字缩放仍可用，上限取推断默认值。
            currentZoomNum = 0;
            maxZoomNum = 0;
        }
        refreshZoomLabel();
        applyPtzEnabledUi();
        Log.i(TAG, "zoom get videoChn=" + zoomVideoChn + " flexed=" + flexed
                + " num=" + num + " max=" + maxNum);
    }

    private void onZoomSet(byte[] p) {
        if (p == null || p.length < 10) {
            return;
        }
        // 原版构造器：state@4、videoChn@8、zoomChn@12、zoomNum@13 → payload 0/4/8/9。
        int state = readIntLE(p, 0);
        int num = p[9] & 0xFF;
        Log.i(TAG, "zoom set state=" + state + " zoomNum=" + num);
        if (state == 0) {
            currentZoomNum = (num == 1) ? 0 : num;
            if (currentZoomNum > maxZoomNum) {
                currentZoomNum = maxZoomNum;
            }
            applyLocalZoom();
            refreshZoomLabel();
        }
    }

    // ------------------------------------------------------------- 方向设置（左右/上下翻转）

    private void openDirectionDialog() {
        if (!ptzEnabled) {
            return;
        }
        LinearLayout body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        body.setPadding(0, dp(2), 0, dp(4));
        body.addView(sheetToggleRow("云台左右翻转", ptzLeftRightMirror, checked -> {
            ptzLeftRightMirror = checked;
            saveMirror(KEY_LR_MIRROR, checked);
        }));
        body.addView(sheetDivider());
        body.addView(sheetToggleRow("云台上下翻转", ptzUpDownMirror, checked -> {
            ptzUpDownMirror = checked;
            saveMirror(KEY_UD_MIRROR, checked);
        }));
        showBottomSheet("云台方向设置", body, "完成", this::dismissSheet);
    }

    private void saveMirror(String key, boolean value) {
        getSharedPreferences(PREF_PTZ, MODE_PRIVATE).edit().putBoolean(key, value).apply();
    }

    // ------------------------------------------------------------- 云台校准（回原点 → 自动校准）

    private void addCalibrationStatus(LinearLayout panel) {
        calibrationStatusView = tv("", 11, 0xFF8F98A6, false);
        calibrationStatusView.setGravity(Gravity.CENTER);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp.topMargin = dp(8);
        panel.addView(calibrationStatusView, lp);
    }

    private void setCalibrationStatus(String text) {
        if (calibrationStatusView != null) {
            calibrationStatusView.setText(text);
        }
    }

    /** 校准入口可见性：AOV（或测试 forceAov）+ 有云台 + 非 shouldHindPtz/telecontrolCar。 */
    private boolean calibrationVisible() {
        return (aovSupported || forceAov) && ptzEntryVisible();
    }

    /** 点校准 → 弹进度框 → IOTYPE_GOTO_PTZ_ORIGIN；result=0 后由 onCmd 触发 IOTYPE_ADJUST_PTZ。 */
    private void startCalibration() {
        if (!ptzEnabled || !calibrationVisible() || calibrating) {
            return;
        }
        PpcsSession s = session;
        if (s == null) {
            return;
        }
        calibrating = true;
        setCalibrationStatus("正在回原点…");
        showCalibrationDialog();
        int ret = s.sendGotoPtzOrigin();
        Log.i(TAG, "calibration goto origin ret=" + ret);
        if (ret < 0) {
            finishCalibration(false);
        }
    }

    /** 自绘校准卡片：82dp 圆环进度、60s、文案「正在自动校准中，请稍后...」。 */
    private void showCalibrationDialog() {
        dismissCalibrationDialog();
        dismissSheet();
        if (modalHost == null) {
            return;
        }
        FrameLayout overlay = new FrameLayout(this);
        overlay.setBackgroundColor(0x99000000);
        overlay.setClickable(true); // 校准中不允许点外关闭

        FrameLayout wrap = new FrameLayout(this);
        SystemBars.applyInsetsPadding(wrap);

        LinearLayout card = new LinearLayout(this);
        card.setOrientation(LinearLayout.VERTICAL);
        card.setGravity(Gravity.CENTER_HORIZONTAL);
        card.setBackground(shape(WHITE, 24, 0, 0));
        card.setPadding(dp(24), dp(22), dp(24), dp(14));
        card.setClickable(true);

        calibrationMsg = tv("正在自动校准中，请稍后...", 15, INK, false);
        calibrationMsg.setGravity(Gravity.CENTER);
        card.addView(calibrationMsg, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        FrameLayout ringWrap = new FrameLayout(this);
        calibrationRing = new CalibrationRingView(this);
        calibrationRing.setMax(CALIBRATION_SECONDS);
        calibrationRing.setProgress(0);
        ringWrap.addView(calibrationRing, new FrameLayout.LayoutParams(dp(82), dp(82), Gravity.CENTER));
        calibrationPercent = tv("0%", 14, INK, true);
        calibrationPercent.setGravity(Gravity.CENTER);
        ringWrap.addView(calibrationPercent,
                new FrameLayout.LayoutParams(FrameLayout.LayoutParams.WRAP_CONTENT,
                        FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.CENTER));
        LinearLayout.LayoutParams ringLp = new LinearLayout.LayoutParams(dp(82), dp(82));
        ringLp.topMargin = dp(14);
        card.addView(ringWrap, ringLp);

        calibrationCancel = tv("取消", 15, ACCENT, true);
        calibrationCancel.setGravity(Gravity.CENTER);
        calibrationCancel.setPadding(dp(16), dp(12), dp(16), dp(12));
        calibrationCancel.setBackground(new RippleDrawable(ColorStateList.valueOf(0x140A6CFF), null, null));
        calibrationCancel.setOnClickListener(v -> {
            // 用户中途取消/关闭成功框：取消时结束本轮，允许重新点校准。
            if (calibrating) {
                calibrating = false;
                setCalibrationStatus("已取消校准");
            }
            dismissCalibrationDialog();
        });
        LinearLayout.LayoutParams cancelLp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, dp(44));
        cancelLp.topMargin = dp(8);
        card.addView(calibrationCancel, cancelLp);

        FrameLayout.LayoutParams cardLp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.CENTER);
        cardLp.leftMargin = dp(36);
        cardLp.rightMargin = dp(36);
        wrap.addView(card, cardLp);

        overlay.addView(wrap, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        modalHost.addView(overlay, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        modalHost.setVisibility(View.VISIBLE);
        calibrationModal = overlay;
        overlay.setAlpha(0f);
        overlay.animate().alpha(1f).setDuration(160).start();

        calibrationSeconds = 0;
        handler.postDelayed(calibrationTicker, 1000);
    }

    /** 成功态：隐藏进度环，文案改「自动校准成功」，按钮改「关闭」。 */
    private void showCalibrationSuccess() {
        if (calibrationModal == null) {
            return;
        }
        handler.removeCallbacks(calibrationTicker);
        if (calibrationRing != null) {
            calibrationRing.setVisibility(View.GONE);
        }
        if (calibrationPercent != null) {
            calibrationPercent.setVisibility(View.GONE);
        }
        if (calibrationMsg != null) {
            calibrationMsg.setText("自动校准成功");
        }
        if (calibrationCancel != null) {
            calibrationCancel.setText("关闭");
        }
    }

    private void dismissCalibrationDialog() {
        handler.removeCallbacks(calibrationTicker);
        View overlay = calibrationModal;
        calibrationModal = null;
        if (overlay != null && modalHost != null) {
            modalHost.removeView(overlay);
        }
        updateModalHost();
        calibrationRing = null;
        calibrationPercent = null;
        calibrationMsg = null;
        calibrationCancel = null;
    }

    private void onGotoOrigin(byte[] p) {
        if (!calibrating) {
            return;
        }
        int result = (p != null && p.length >= 4) ? readIntLE(p, 0) : -1;
        if (result == 0) {
            setCalibrationStatus("正在校准…");
            PpcsSession s = session;
            int ret = s == null ? -1 : s.sendAdjustPtz(50, 0);
            Log.i(TAG, "calibration adjust ret=" + ret);
        } else {
            finishCalibration(false);
        }
    }

    private void onAdjustPtz(byte[] p) {
        if (!calibrating) {
            return;
        }
        int result = (p != null && p.length >= 4) ? readIntLE(p, 0) : -1;
        finishCalibration(result == 0);
    }

    /** 工作模式应答（1537）：payload[0]=workMode、[4]=isHaveWarePir、[8]=aovFrameSeconds（原版 构造器 offset 4/8/12 对应 payload 0/4/8）。
     *  aovFrameSeconds 非 0 即 AOV 设备，决定校准入口是否显示（原版 SingleLiveFragment.updateCalibrationVisibility）。 */
    private void onWorkMode(byte[] p) {
        if (p == null || p.length < 4) {
            return;
        }
        int workMode = readIntLE(p, 0);
        int aovFrameSeconds = p.length >= 12 ? readIntLE(p, 8) : 0;
        boolean aov = aovFrameSeconds != 0;
        Log.i(TAG, "work mode workMode=" + workMode + " aovFrameSeconds=" + aovFrameSeconds + " aov=" + aov);
        aovSupported = aov;
        // 面板若已打开，按 AOV 重建以显示/隐藏「校准」。
        if (ptzPanelOpen) {
            rebuildOverlay();
        }
    }

    private void finishCalibration(boolean ok) {
        calibrating = false;
        setCalibrationStatus(ok ? "校准成功" : "校准失败");
        if (ok) {
            showCalibrationSuccess();
        } else {
            dismissCalibrationDialog();
            toast("设置失败");
        }
    }

    // ------------------------------------------------------------- 云台通道（4112 / 4113）

    /**
     * 云台入口是否可用（原版 isHavePtz 语义）：无 4113 时仅 nowChannel==0；有列表时取 ptzChn，
     * -1 视为无云台；多目机型取 ptzInfoList[0].ptzChn[nowChannel]。另叠加机型门控。
     */
    private boolean ptzEntryVisible() {
        if (!canPtz) {
            return false;
        }
        if (DeviceGates.shouldHindPtz(devType) || DeviceGates.isTelecontrolCar(devType)) {
            return false;
        }
        List<PtzInfoEntry> list = ptzInfoList;
        if (list == null) {
            return channel == 0;
        }
        if (DeviceGates.multiLensPtz(devType)) {
            if (list.isEmpty()) {
                return false;
            }
            byte[] chns = list.get(0).ptzChn;
            return channel >= 0 && channel < chns.length && chns[channel] != -1;
        }
        if (channel < 0 || channel > list.size() - 1) {
            return false;
        }
        return list.get(channel).ptzChn[0] != -1;
    }

    /**
     * 云台指令 p1（原版 LiveViewModel.ptz()）：多目机型取 ptzInfoList[0].ptzChn[nowChannel]；
     * 其余取 ptzInfoList[nowChannel].ptzChn[0]；越界/无列表回落到 isTelecontrolCar?1:0。
     * 注意：ptzChn 字节按原样返回（-1 表示无云台，入口会被 ptzEntryVisible 关掉）。
     */
    private int computePtzChannel() {
        int fallback = DeviceGates.isTelecontrolCar(devType) ? 1 : 0;
        List<PtzInfoEntry> list = ptzInfoList;
        if (list == null) {
            return fallback;
        }
        if (DeviceGates.multiLensPtz(devType)) {
            if (!list.isEmpty()) {
                byte[] chns = list.get(0).ptzChn;
                if (channel >= 0 && channel < chns.length) {
                    return chns[channel];
                }
            }
            return fallback;
        }
        if (channel >= 0 && channel <= list.size() - 1) {
            return list.get(channel).ptzChn[0];
        }
        return fallback;
    }

    /**
     * 4113 应答：payload[0]=条目数；每条 12B：videoChn i32@0、ptzChn[8]@4。
     * 偏移换算：原版构造器 count@bArr[4]、条目自 bArr[8] 起 → 我方 payload 0 / 4（bArr 前 4B 为 cmdType）。
     */
    private void onPtzInfo(byte[] p) {
        if (p == null || p.length < 4) {
            Log.w(TAG, "ptz info too short len=" + (p == null ? -1 : p.length));
            return;
        }
        boolean before = ptzEntryVisible();
        int count = readIntLE(p, 0);
        int max = (p.length - 4) / 12;
        int n = Math.max(0, Math.min(count, max));
        List<PtzInfoEntry> list = new ArrayList<>(n);
        for (int i = 0; i < n; i++) {
            int off = 4 + i * 12;
            int videoChn = readIntLE(p, off);
            byte[] chn = new byte[8];
            System.arraycopy(p, off + 4, chn, 0, 8);
            list.add(new PtzInfoEntry(videoChn, chn));
            Log.i(TAG, "ptz info[" + i + "] videoChn=" + videoChn
                    + " ptzChn=" + Arrays.toString(chn));
        }
        if (count > max) {
            Log.w(TAG, "ptz info count=" + count + " 超出 payload 可容纳条目 " + max + "，仅解析前 " + n + " 条");
        }
        ptzInfoList = list;
        Log.i(TAG, "ptz info count=" + count + " parsed=" + n + " nowChannel=" + channel
                + " ptzChn=" + computePtzChannel());
        boolean after = ptzEntryVisible();
        if (before != after) {
            if (!after) {
                ptzEnabled = false;
                ptzPanelOpen = false;
            }
            rebuildOverlay();
            if (after && streaming) {
                setPtzEnabled(true);
            }
            if (ptzPanelOpen) {
                queryZoom();
            }
        }
    }

    // ------------------------------------------------------------- 命令应答分发

    @Override
    public void onCmd(int cmdType, byte[] payload) {
        runOnUiThread(() -> {
            if (closed) {
                return;
            }
            switch (cmdType) {
                case Cmd.T_ZOOM_GET_RESP:
                    onZoomGet(payload);
                    break;
                case Cmd.T_ZOOM_SET_RESP:
                    onZoomSet(payload);
                    break;
                case Cmd.T_GOTO_PTZ_ORIGIN_RESP:
                    onGotoOrigin(payload);
                    break;
                case Cmd.T_ADJUST_PTZ_RESP:
                    onAdjustPtz(payload);
                    break;
                case Cmd.T_WORK_MODE_RESP:
                    onWorkMode(payload);
                    break;
                case Cmd.T_GET_PTZ_INFO_RESP:
                    onPtzInfo(payload);
                    break;
                default:
                    break;
            }
        });
    }

    private static int readIntLE(byte[] b, int off) {
        return (b[off] & 0xFF) | ((b[off + 1] & 0xFF) << 8)
                | ((b[off + 2] & 0xFF) << 16) | ((b[off + 3] & 0xFF) << 24);
    }

    private void sendPtz(int action) {
        int sent = applyMirror(action);
        int ptzChn = computePtzChannel();
        int ret = sendPtzToActive(sent, ptzChn, ptzSpeed, 0);
        Log.i(TAG, String.format(Locale.US, "ptz action=%d sent=%d p1=%d p2=%d p3=%d ret=%d",
                action, sent, ptzChn, ptzSpeed, 0, ret));
    }

    /** 原版 LiveViewModel.ptz：左右翻转 3↔6 对调、上下翻转 1↔2 对调，其余方向不变。 */
    private int applyMirror(int action) {
        if (ptzLeftRightMirror) {
            if (action == 3) {
                return 6;
            }
            if (action == 6) {
                return 3;
            }
        }
        if (ptzUpDownMirror) {
            if (action == 1) {
                return 2;
            }
            if (action == 2) {
                return 1;
            }
        }
        return action;
    }

    /** 插件 ptz 与页面方向键共用：转发给当前会话（channel, speed, sub）；无会话返回 -1。 */
    static int sendPtzToActive(int action, int channel, int speed, int sub) {
        PpcsSession s = activeSession;
        if (s == null) {
            return -1;
        }
        return s.sendPtz(action, channel, speed, sub);
    }

    /** 插件 ptz 入口：p1 用当前页按 4113/通道算出的云台通道（无页面时回落 0）。 */
    static int sendPtzFromPlugin(int action, int speed) {
        LivePlayerActivity a = current;
        int ptzChn = a == null ? 0 : a.computePtzChannel();
        return sendPtzToActive(action, ptzChn, speed, 0);
    }

    /** 插件 stop 调用：让当前播放页退出。 */
    static void finishActive() {
        LivePlayerActivity a = current;
        if (a != null) {
            a.runOnUiThread(() -> a.close("stop"));
        }
    }

    /**
     * 切换视角（多镜头）：多路码流已在同一会话并发读（CH2/CH5/CH6），
     * 这里只换「哪一路喂给主画面」——重建解码器等新通道的关键帧，不再重开会话。
     */
    private void switchView(int idx) {
        if (idx < 0 || idx >= channelCount || idx == channel) {
            return;
        }
        channel = idx;
        Log.i(TAG, "view=" + channel + " ppcsCh=" + ppcsChannelOf(channel));
        // 切视角重置本地数字缩放（变焦状态按通道独立，原版按 nowChannel 取值）。
        currentZoomNum = 0;
        maxZoomNum = 0;
        zoomSupported = forceZoomProtocol;
        if (surfaceView != null) {
            applyLocalZoom();
        }
        HevcDecoder old = decoder;
        decoder = null;
        if (old != null) {
            old.release();
        }
        Surface s = surface;
        if (s != null && s.isValid()) {
            decoder = new HevcDecoder(s);
        }
        firstFrameLogged = false;
        firstFrameElapsedMs = -1;
        fpsValue = 0;
        framesInWindow = 0;
        refreshZoomLabel();
        if (ptzPanelOpen) {
            queryZoom();
        }
    }

    private void toggleOrientation() {
        boolean wantLandscape = !landscape;
        setRequestedOrientation(wantLandscape
                ? ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
                : ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT);
    }

    private void reconnectLive() {
        if (forceNoHevc || unsupportedShown) {
            return;
        }
        stopPlayback();
        startLive();
    }

    @Override
    public void onConfigurationChanged(Configuration newConfig) {
        super.onConfigurationChanged(newConfig);
        // 普通面板随横竖屏关闭；校准弹层在 modalHost 中保留。
        dismissSheet();
        // manifest 声明了 configChanges，Activity 不重建：只重排覆盖层，SurfaceView/解码器保持不动。
        rebuildOverlay();
    }

    @Override
    protected void onResume() {
        super.onResume();
        resumed = true;
        if (forceNoHevc || unsupportedShown) {
            return;
        }
        if (surface != null && surface.isValid()) {
            startLive();
        }
    }

    @Override
    protected void onPause() {
        resumed = false;
        stopMediaTools();
        stopPlayback();
        super.onPause();
    }

    private void startLive() {
        if (session != null || surface == null || !surface.isValid()) {
            return;
        }
        decoder = new HevcDecoder(surface);

        PpcsSession.Config cfg = new PpcsSession.Config();
        cfg.did = did;
        cfg.pwd = pwd;
        cfg.initStr = BuildConfig.PPCS_INIT_STR;
        cfg.initKey = BuildConfig.PPCS_INIT_KEY;
        cfg.mode = BuildConfig.PPCS_MODE;
        cfg.resolution = clampQuality(quality);
        cfg.userId = BuildConfig.PPCS_USER_ID;
        // 多镜头走同会话并发读 CH2/CH5/CH6（原版 FakeThree 路径），起流本身只拉主通道。
        cfg.channel = 0;
        // 假三目只起 CH2 + CH5 两路读线程（原版 readLiveData 对 FakeThree 也只开 _2 一路）。
        cfg.channelCount = fakeThree ? Math.min(channelCount, 2) : channelCount;

        PpcsSession s = new PpcsSession(cfg, this);
        session = s;
        activeSession = s;
        startAtMs = SystemClock.elapsedRealtime();
        fpsWindowStart = startAtMs;
        // 重新起播（onResume / 重连 / 切换通道）重置首帧、fps 与错误标记
        firstFrameLogged = false;
        firstFrameElapsedMs = -1;
        framesInWindow = 0;
        fpsValue = 0;
        errorScheduled = false;
        streaming = false;
        setPtzEnabled(false);
        Log.i(TAG, "start did_len=" + (did == null ? 0 : did.length())
                + " mode=" + cfg.mode + " channel=" + cfg.channel
                + " channels=" + cfg.channelCount + " quality=" + cfg.resolution
                + " view=" + channel);
        setStatus("连接中…");
        updateMetrics();
        handler.removeCallbacks(fpsTicker);
        handler.postDelayed(fpsTicker, 1000);
        s.start();
    }

    private void stopPlayback() {
        handler.removeCallbacks(fpsTicker);
        framesInWindow = 0;
        streaming = false;
        setPtzEnabled(false);
        PpcsSession s = session;
        session = null;
        if (activeSession == s) {
            activeSession = null;
        }
        if (s != null) {
            s.stop();
        }
        HevcDecoder d = decoder;
        decoder = null;
        if (d != null) {
            d.release();
        }
    }

    @Override
    public void onState(int state, String detail) {
        runOnUiThread(() -> {
            if (closed) {
                return;
            }
            Log.i(TAG, "state detail=" + detail);
            switch (state) {
                case PpcsSession.STATE_CONNECTING:
                    setStatus("连接中…");
                    break;
                case PpcsSession.STATE_CONNECTED:
                    setStatus("已连接，登录中…");
                    break;
                case PpcsSession.STATE_LOGGED_IN:
                    setStatus("登录成功，起流中…");
                    break;
                case PpcsSession.STATE_STREAMING:
                    setStatus("已连接");
                    streaming = true;
                    setPtzEnabled(true);
                    break;
                case PpcsSession.STATE_ERROR:
                    onSessionError(detail);
                    break;
                default:
                    // STATE_CLOSED：本页主动 stop 或错误已单独处理后触发，无需再处理
                    break;
            }
        });
    }

    @Override
    public void onFrame(int ch, byte[] data, long pts, int sub) {
        if (closed || unsupportedFlag || data == null) {
            return;
        }
        if (expanded && channelCount > 1) {
            // 面板模式：每路各自解码；fps/码率按「当前视角」那一路统计（与单画面口径一致）
            boolean current = ch == ppcsChannelOf(channel);
            if (current) {
                bytesInWindow += data.length;
            }
            boolean fedAny = false;
            for (Panel p : panels) {
                if (p.ch == ch && feedPanel(p, data, pts)) {
                    fedAny = true;
                }
            }
            if (fedAny && current) {
                framesInWindow++;
            }
            return;
        }
        // 单画面只用当前视角那一路（ch 为 PPCS 读通道 2/5/6）
        if (ch != ppcsChannelOf(channel)) {
            return;
        }
        bytesInWindow += data.length;
        StreamRecorder r = recorder;
        if (r != null) {
            r.write(data);
        }
        HevcDecoder d = decoder;
        if (d == null) {
            return;
        }
        try {
            boolean fed = d.feed(data, pts);
            if (fed) {
                framesInWindow++;
                if (!firstFrameLogged) {
                    firstFrameLogged = true;
                    firstFrameElapsedMs = SystemClock.elapsedRealtime() - startAtMs;
                    Log.i(TAG, "first-frame elapsed=" + firstFrameElapsedMs + "ms");
                    if (deviceId > 0 && channel == 0 && !thumbCaptured && Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
                        thumbCaptured = true;
                        Handler main = new Handler(Looper.getMainLooper());
                        main.postDelayed(this::captureThumbnail, 400L);
                    }
                    runOnUiThread(() -> {
                        if (closed) {
                            return;
                        }
                        if (statusView != null) {
                            statusView.setVisibility(View.GONE);
                        }
                        updateMetrics();
                    });
                }
            }
        } catch (UnsupportedHevcException e) {
            Log.e(TAG, "HEVC 解码器不可用: " + e.getMessage());
            unsupportedFlag = true;
            runOnUiThread(this::showUnsupported);
        } catch (RuntimeException e) {
            Log.e(TAG, "decode failed: " + e);
            unsupportedFlag = true;
            runOnUiThread(() -> onSessionError("解码失败：" + e.getMessage()));
        }
    }

    private Panel panelFor(int ch) {
        for (Panel p : panels) {
            if (p.ch == ch) {
                return p;
            }
        }
        return null;
    }

    /** 设备音频帧（VFrameType==0）：仅在「声音」开启时喂给 AudioPlayer。 */
    @Override
    public void onAudio(int ch, byte[] data, int codecId, long pts) {
        if (closed) {
            return;
        }
        AudioPlayer p = audioPlayer;
        if (p != null && soundOn) {
            p.feed(data, codecId);
        }
    }

    /** 多面板里的一路：喂自己的解码器；首帧/失败只影响这一路。返回是否已交给解码器。 */
    private boolean feedPanel(Panel p, byte[] data, long pts) {
        HevcDecoder d = p.decoder;
        if (d == null) {
            return false;
        }
        try {
            boolean fed = d.feed(data, pts);
            if (fed && !p.firstFrame) {
                p.firstFrame = true;
                Log.i(TAG, "panel " + p.index + " first-frame ch=" + p.ch);
                TextView ph = p.ph;
                if (ph != null) {
                    runOnUiThread(() -> ph.setVisibility(View.GONE));
                }
            }
            return fed;
        } catch (UnsupportedHevcException e) {
            Log.e(TAG, "panel " + p.index + " HEVC 不可用: " + e.getMessage());
        } catch (RuntimeException e) {
            Log.e(TAG, "panel " + p.index + " decode failed: " + e);
        }
        return false;
    }

    /** 首帧后抓一帧存成缩略图；只在 Android 7.0+ 尝试，失败只记日志，不影响播放。 */
    private void captureThumbnail() {
        if (closed || surfaceView == null || surfaceView.getWidth() <= 0 || surfaceView.getHeight() <= 0) {
            return;
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.N) {
            return;
        }
        try {
            Bitmap shot = Bitmap.createBitmap(surfaceView.getWidth(), surfaceView.getHeight(), Bitmap.Config.ARGB_8888);
            PixelCopy.request(surfaceView, shot, (copyResult) -> {
                if (copyResult != PixelCopy.SUCCESS) {
                    Log.w(TAG, "thumbnail PixelCopy failed: " + copyResult);
                    return;
                }
                saveThumbnail(shot);
            }, new Handler(Looper.getMainLooper()));
        } catch (RuntimeException e) {
            Log.w(TAG, "thumbnail capture failed: " + e.getMessage());
        }
    }

    private void saveThumbnail(Bitmap shot) {
        try {
            int outW = Math.min(shot.getWidth(), 480);
            int outH = Math.max(1, shot.getHeight() * outW / shot.getWidth());
            Bitmap scaled = Bitmap.createScaledBitmap(shot, outW, outH, true);
            File dir = new File(getFilesDir(), "thumbs");
            if (!dir.exists() && !dir.mkdirs()) {
                Log.w(TAG, "thumbnail dir create failed");
                return;
            }
            File tmp = new File(dir, deviceId + ".jpg.tmp");
            File out = new File(dir, deviceId + ".jpg");
            try (FileOutputStream fos = new FileOutputStream(tmp)) {
                scaled.compress(Bitmap.CompressFormat.JPEG, 80, fos);
            }
            if (out.exists() && !out.delete()) {
                Log.w(TAG, "thumbnail old file delete failed");
            }
            if (!tmp.renameTo(out)) {
                Log.w(TAG, "thumbnail rename failed");
            }
            if (scaled != shot) {
                scaled.recycle();
            }
            shot.recycle();
        } catch (RuntimeException | java.io.IOException e) {
            Log.w(TAG, "thumbnail save failed: " + e.getMessage());
        }
    }

    private void onSessionError(String detail) {
        if (closed || unsupportedShown) {
            return;
        }
        streaming = false;
        setPtzEnabled(false);
        Log.e(TAG, "play error: " + detail);
        setStatus("错误：" + detail);
        if (errorScheduled) {
            return;
        }
        errorScheduled = true;
        String reason = "connect-failed:" + detail;
        statusView.postDelayed(() -> {
            if (!closed && !unsupportedShown) {
                exitReason = reason;
                close(reason);
            }
        }, 1200);
    }

    /** 解码器不可用：停留在页面显示提示，用户按返回后带 "no-hevc" 关闭。 */
    private void showUnsupported() {
        if (closed || unsupportedShown) {
            return;
        }
        unsupportedShown = true;
        unsupportedFlag = true;
        exitReason = "no-hevc";
        stopPlayback();
        Log.w(TAG, "show no-hevc hint");
        showNoHevcHint();
    }

    private void showNoHevcHint() {
        ptzPanelOpen = false;
        rebuildOverlay();
    }

    private void setStatus(String text) {
        if (closed || unsupportedShown) {
            return;
        }
        currentStatus = text;
        if (statusView != null) {
            statusView.setText(text);
            statusView.setVisibility(View.VISIBLE);
        }
    }

    private void addStatus(String text, boolean visible) {
        statusView = new TextView(this);
        statusView.setText(text);
        statusView.setTextColor(Color.WHITE);
        statusView.setTextSize(landscape ? 18 : 15);
        statusView.setGravity(Gravity.CENTER);
        statusView.setPadding(dp(18), dp(10), dp(18), dp(10));
        statusView.setBackground(shape(0x99000000, 14, 0, 0));
        statusView.setVisibility(visible ? View.VISIBLE : View.GONE);
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.CENTER);
        if (!landscape) {
            // 竖屏详情页：提示框只占视频区，不能压到下方的信息条与操作行
            int screenH = getResources().getDisplayMetrics().heightPixels;
            int topH = dp(56);
            int centerY = expanded && channelCount > 1
                    ? topH + Math.max(1, screenH - topH - dp(48)) / 2
                    : topH + Math.round(getResources().getDisplayMetrics().widthPixels * 9f / 16f) / 2;
            lp.gravity = Gravity.TOP | Gravity.CENTER_HORIZONTAL;
            lp.topMargin = Math.max(topH, centerY - dp(18));
        }
        root.addView(statusView, lp);
    }

    private void updateMetrics() {
        if (metricsView != null) {
            metricsView.setText(buildMetricsText());
        }
    }

    /** 视频与面板的时间戳（每秒刷新，格式与原版 tv_osd 一致：yyyy/MM/dd HH:mm:ss）。 */
    private void updateTimestamps() {
        String text = new java.text.SimpleDateFormat("yyyy/MM/dd HH:mm:ss", Locale.CHINA)
                .format(new java.util.Date());
        if (tsView != null) {
            tsView.setText(text);
        }
        for (Panel p : panels) {
            if (p.ts != null) {
                p.ts.setText(text);
            }
        }
    }

    /** 「93.24KB/s · 15 fps · 640×360」：码率/fps 来自 onFrame 计数近似；分辨率取解码器/默认。 */
    private CharSequence buildMetricsText() {
        int w = 640;
        int h = 360;
        HevcDecoder d = decoder;
        if (expanded && channelCount > 1) {
            Panel p = panelFor(ppcsChannelOf(channel));
            if (p != null) {
                d = p.decoder;
            }
        }
        if (d != null) {
            int dw = d.getWidth();
            int dh = d.getHeight();
            if (dw > 0 && dh > 0) {
                w = dw;
                h = dh;
            }
        }
        String ratePart = String.format(Locale.US, "%.2fKB/s", (float) kbpsValue);
        String rest = " · " + fpsValue + " fps · " + w + "×" + h;
        SpannableString s = new SpannableString(ratePart + rest);
        s.setSpan(new StyleSpan(Typeface.BOLD), 0, ratePart.length(), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        s.setSpan(new ForegroundColorSpan(landscape ? Color.WHITE : INK), 0, ratePart.length(),
                Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        return s;
    }

    private void handleBack() {
        if (calibrationModal != null) {
            return; // 校准弹层不可返回关闭，与旧 AlertDialog 一致
        }
        if (currentSheet != null) {
            dismissSheet();
            return;
        }
        close(exitReason != null ? exitReason : "back");
    }

    @Override
    public void onBackPressed() {
        handleBack();
    }

    private void close(String reason) {
        if (closed) {
            return;
        }
        closed = true;
        Log.i(TAG, "close reason=" + reason);
        stopMediaTools();
        dismissSheet();
        dismissCalibrationDialog();
        LiveNativePlugin.onClosed(reason);
        finish();
    }

    /** 离开播放 / 切流前的收尾：停录像、停对讲、停声音。 */
    private void stopMediaTools() {
        stopRecord(false);
        stopTalk();
        stopSound();
    }

    @Override
    protected void onDestroy() {
        handler.removeCallbacks(fpsTicker);
        handler.removeCallbacks(toastHide);
        dismissSheet();
        dismissCalibrationDialog();
        if (toastView != null && toastHost != null) {
            toastHost.removeView(toastView);
            toastView = null;
        }
        if (!closed && isFinishing()) {
            closed = true;
            LiveNativePlugin.onClosed(exitReason != null ? exitReason : "back");
        }
        stopPlayback();
        if (current == this) {
            current = null;
        }
        super.onDestroy();
    }

    // ------------------------------------------------------------- 自绘弹层（替代系统 AlertDialog/Switch/ProgressBar/Toast）

    /** 菜单面板：标题 + 若干行，点选后先关闭面板再执行原动作。 */
    private void showMenuSheet(String title, List<String> labels, List<Runnable> actions) {
        LinearLayout body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        for (int i = 0; i < labels.size(); i++) {
            if (i > 0) {
                body.addView(sheetDivider());
            }
            final Runnable action = actions.get(i);
            body.addView(sheetMenuRow(labels.get(i), v -> {
                dismissSheet();
                action.run();
            }));
        }
        showBottomSheet(title, body, null, null);
    }

    /** 单选面板内容：右侧自绘圆环指示器。 */
    private LinearLayout buildChoiceBody(String[] labels, int selected, Consumer<Integer> onPick) {
        LinearLayout body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        for (int i = 0; i < labels.length; i++) {
            if (i > 0) {
                body.addView(sheetDivider());
            }
            final int which = i;
            body.addView(sheetChoiceRow(labels[i], i == selected, v -> {
                dismissSheet();
                onPick.accept(which);
            }));
        }
        return body;
    }

    /** 底部白色瓷面面板：遮罩 + 贴底圆角面板，标题 + 可滚动内容 + 可选主按钮。 */
    private void showBottomSheet(String title, View body, String footerLabel, Runnable footerAction) {
        if (modalHost == null || calibrationModal != null) {
            return;
        }
        dismissSheet();
        FrameLayout overlay = new FrameLayout(this);
        overlay.setBackgroundColor(0x99000000);
        overlay.setClickable(true);
        overlay.setOnClickListener(v -> dismissSheet());

        FrameLayout wrap = new FrameLayout(this);
        wrap.setClipChildren(false);
        wrap.setClipToPadding(false);
        SystemBars.applyInsetsPadding(wrap);

        LinearLayout sheet = new LinearLayout(this);
        sheet.setOrientation(LinearLayout.VERTICAL);
        sheet.setBackground(topRoundedBg(24));
        sheet.setClickable(true);
        sheet.setElevation(dpF(10));

        TextView heading = tv(title, 18, INK, true);
        heading.setPadding(dp(20), dp(18), dp(20), dp(8));
        sheet.addView(heading, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        SheetScrollView scroll = new SheetScrollView(this,
                Math.max(dp(160), getResources().getDisplayMetrics().heightPixels * 7 / 10));
        scroll.setFillViewport(false);
        scroll.addView(body, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT));
        sheet.addView(scroll, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        if (footerLabel != null) {
            sheet.addView(sheetDivider());
            TextView btn = sheetPrimaryButton(footerLabel, footerAction);
            LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT, dp(48));
            blp.leftMargin = dp(20);
            blp.rightMargin = dp(20);
            blp.topMargin = dp(12);
            blp.bottomMargin = dp(18);
            sheet.addView(btn, blp);
        } else {
            View pad = new View(this);
            sheet.addView(pad, new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT, dp(10)));
        }

        wrap.addView(sheet, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM));
        overlay.addView(wrap, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        modalHost.addView(overlay, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        modalHost.setVisibility(View.VISIBLE);
        currentSheet = overlay;

        overlay.setAlpha(0f);
        overlay.animate().alpha(1f).setDuration(160).start();
        sheet.setTranslationY(dp(28));
        sheet.animate().translationY(0).setDuration(220).start();
    }

    private void dismissSheet() {
        View overlay = currentSheet;
        currentSheet = null;
        if (overlay != null && modalHost != null) {
            modalHost.removeView(overlay);
        }
        updateModalHost();
    }

    private void updateModalHost() {
        if (modalHost == null) {
            return;
        }
        modalHost.setVisibility(modalHost.getChildCount() > 0 ? View.VISIBLE : View.GONE);
    }

    private GradientDrawable topRoundedBg(float radiusDp) {
        GradientDrawable g = new GradientDrawable();
        g.setColor(WHITE);
        float r = dpF(radiusDp);
        g.setCornerRadii(new float[] {r, r, r, r, 0, 0, 0, 0});
        return g;
    }

    private View sheetDivider() {
        View v = new View(this);
        v.setBackgroundColor(0xFFEEF1F5);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, Math.max(1, dp(1)));
        lp.leftMargin = dp(20);
        lp.rightMargin = dp(20);
        v.setLayoutParams(lp);
        return v;
    }

    private LinearLayout newSheetRow(View.OnClickListener onClick) {
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(dp(20), 0, dp(20), 0);
        row.setClickable(true);
        row.setBackground(new RippleDrawable(ColorStateList.valueOf(0x140B0D12), null, null));
        row.setOnClickListener(onClick);
        row.setLayoutParams(new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, dp(56)));
        return row;
    }

    private LinearLayout sheetMenuRow(String label, View.OnClickListener onClick) {
        LinearLayout row = newSheetRow(onClick);
        row.addView(tv(label, 16, INK, false),
                new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
        TextView chevron = tv("›", 22, 0xFFA8B0BD, false);
        chevron.setIncludeFontPadding(false);
        row.addView(chevron, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT));
        row.setContentDescription(label);
        return row;
    }

    private LinearLayout sheetChoiceRow(String label, boolean selected, View.OnClickListener onClick) {
        LinearLayout row = newSheetRow(onClick);
        row.addView(tv(label, 16, INK, false),
                new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
        row.addView(sheetRadio(selected));
        row.setContentDescription(label + (selected ? "，已选中" : ""));
        return row;
    }

    /** 自绘单选指示器：22dp 圆环，选中时加 10dp 主色实心点。 */
    private View sheetRadio(boolean selected) {
        FrameLayout box = new FrameLayout(this);
        View outer = new View(this);
        GradientDrawable ring = new GradientDrawable();
        ring.setShape(GradientDrawable.OVAL);
        ring.setColor(WHITE);
        ring.setStroke(dp(selected ? 2 : 1), selected ? ACCENT : 0xFFC7CFDA);
        outer.setBackground(ring);
        box.addView(outer, new FrameLayout.LayoutParams(dp(22), dp(22), Gravity.CENTER));
        if (selected) {
            View dot = new View(this);
            GradientDrawable d = new GradientDrawable();
            d.setShape(GradientDrawable.OVAL);
            d.setColor(ACCENT);
            dot.setBackground(d);
            box.addView(dot, new FrameLayout.LayoutParams(dp(10), dp(10), Gravity.CENTER));
        }
        box.setLayoutParams(new LinearLayout.LayoutParams(dp(24), dp(24)));
        return box;
    }

    /** 开关行：整行可点，右侧自绘开关；状态回调沿用原 SharedPreferences 保存。 */
    private LinearLayout sheetToggleRow(String label, boolean checked, Consumer<Boolean> onChange) {
        LinearLayout row = newSheetRow(null);
        row.addView(tv(label, 16, INK, false),
                new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
        SheetSwitch sw = new SheetSwitch(label, checked, onChange);
        row.addView(sw);
        row.setOnClickListener(v -> sw.performClick());
        row.setContentDescription(label);
        return row;
    }

    private void addInfoRow(LinearLayout body, String label, String value) {
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setPadding(dp(20), dp(10), dp(20), dp(10));
        TextView k = tv(label, 13, 0xFF626A77, false);
        row.addView(k, new LinearLayout.LayoutParams(dp(76),
                LinearLayout.LayoutParams.WRAP_CONTENT));
        TextView v = tv(value == null ? "" : value, 15, INK, false);
        v.setLineSpacing(0f, 1.15f);
        row.addView(v, new LinearLayout.LayoutParams(0,
                LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
        body.addView(row, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));
    }

    private TextView sheetPrimaryButton(String label, Runnable action) {
        TextView b = tv(label, 15, WHITE, true);
        b.setGravity(Gravity.CENTER);
        b.setIncludeFontPadding(false);
        b.setBackground(new RippleDrawable(ColorStateList.valueOf(0x33FFFFFF),
                shape(ACCENT, 14, 0, 0), null));
        b.setOnClickListener(v -> action.run());
        b.setContentDescription(label);
        return b;
    }

    /** 自绘开关：46×28dp 轨道 + 22dp 滑钮，替换系统 Switch。 */
    private final class SheetSwitch extends FrameLayout {
        private final FrameLayout trackBox;
        private final View thumb;
        private final String labelText;
        private boolean checked;

        SheetSwitch(String label, boolean initial, Consumer<Boolean> onChange) {
            super(LivePlayerActivity.this);
            labelText = label;
            checked = initial;
            setLayoutParams(new LinearLayout.LayoutParams(dp(56), dp(44)));
            setClickable(true);
            setFocusable(true);
            trackBox = new FrameLayout(LivePlayerActivity.this);
            addView(trackBox, new LayoutParams(dp(46), dp(28), Gravity.CENTER));
            thumb = new View(LivePlayerActivity.this);
            LayoutParams thlp = new LayoutParams(dp(22), dp(22),
                    Gravity.CENTER_VERTICAL | Gravity.START);
            thlp.leftMargin = dp(3);
            trackBox.addView(thumb, thlp);
            setOnClickListener(v -> {
                checked = !checked;
                applyVisual(true);
                if (onChange != null) {
                    onChange.accept(checked);
                }
            });
            applyVisual(false);
        }

        private void applyVisual(boolean animate) {
            trackBox.setBackground(shape(checked ? ACCENT : 0xFFDDE2EA, 14, 0, 0));
            thumb.setBackground(shape(WHITE, 11, 0, 0));
            thumb.setElevation(dpF(1));
            float tx = checked ? dpF(18) : 0f;
            if (animate) {
                thumb.animate().translationX(tx).setDuration(160).start();
            } else {
                thumb.setTranslationX(tx);
            }
            setContentDescription(labelText + (checked ? "，已开启" : "，已关闭"));
        }
    }

    /** 限制最大高度的滚动容器：菜单在横屏等矮屏里可滚动而不顶出屏幕。 */
    private static final class SheetScrollView extends ScrollView {
        private final int maxHeight;

        SheetScrollView(Context context, int maxHeight) {
            super(context);
            this.maxHeight = maxHeight;
            // 去掉系统滚动条、边缘发光与拖拽拉伸等原生滚动效果。
            setVerticalScrollBarEnabled(false);
            setHorizontalScrollBarEnabled(false);
            setOverScrollMode(View.OVER_SCROLL_NEVER);
            setVerticalFadingEdgeEnabled(false);
        }

        @Override
        protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
            super.onMeasure(widthMeasureSpec,
                    MeasureSpec.makeMeasureSpec(maxHeight, MeasureSpec.AT_MOST));
        }
    }

    // ------------------------------------------------------------- 样式工具

    private TextView tv(String text, float sizeSp, int color, boolean bold) {
        TextView t = new TextView(this);
        t.setText(text);
        t.setTextSize(sizeSp);
        t.setTextColor(color);
        if (bold) {
            t.setTypeface(Typeface.DEFAULT_BOLD);
        }
        return t;
    }

    private GradientDrawable shape(int color, float radiusDp, int strokeColor, float strokeDp) {
        GradientDrawable g = new GradientDrawable();
        g.setColor(color);
        g.setCornerRadius(dpF(radiusDp));
        if (strokeDp > 0) {
            g.setStroke(Math.max(1, Math.round(dpF(strokeDp))), strokeColor);
        }
        return g;
    }

    /**
     * 瓷石质感底：无描边，面层只留极浅的自上而下冷调渐变（顶部近白、底部偏冷灰），
     * 立体感交给外投影（见 softShadow），对应参考图「白瓷片浮在浅底上」的做法。
     */
    private GradientDrawable porcelain(int base, float radiusDp) {
        GradientDrawable face = new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM,
                new int[] {mixColor(base, 0xFFFFFFFF, 0.16f), mixColor(base, 0xFF9AA7BF, 0.10f)});
        face.setCornerRadius(dpF(radiusDp));
        return face;
    }

    /** 瓷面卡片的悬浮投影：低透明度冷灰蓝，API 28+ 指定阴影色，低版本用系统默认。 */
    private void softShadow(View v, float elevationDp) {
        v.setElevation(dpF(elevationDp));
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            v.setOutlineSpotShadowColor(0x661A2C52);
            v.setOutlineAmbientShadowColor(0x331A2C52);
        }
    }

    /** 两色按比例混合，ratio 为 0 取 a、1 取 b。 */
    private int mixColor(int a, int b, float ratio) {
        int r = Math.round(Color.red(a) + (Color.red(b) - Color.red(a)) * ratio);
        int g = Math.round(Color.green(a) + (Color.green(b) - Color.green(a)) * ratio);
        int bl = Math.round(Color.blue(a) + (Color.blue(b) - Color.blue(a)) * ratio);
        return Color.argb(255, r, g, bl);
    }

    private GradientDrawable topScrim() {
        return new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM,
                new int[] {0x8C000000, 0x00000000});
    }

    private GradientDrawable bottomScrim() {
        return new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM,
                new int[] {0x00000000, 0xB8000000});
    }

    private GradientDrawable ptzPanelScrim() {
        GradientDrawable g = new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM,
                new int[] {0xB8040608, 0xF7040608});
        float r = dpF(24);
        g.setCornerRadii(new float[] {r, r, r, r, 0, 0, 0, 0});
        return g;
    }

    private final Runnable toastHide = new Runnable() {
        @Override
        public void run() {
            final View v = toastView;
            toastView = null;
            if (v == null) {
                return;
            }
            v.animate().alpha(0f).setDuration(150).withEndAction(() -> {
                if (toastHost != null) {
                    toastHost.removeView(v);
                }
            }).start();
        }
    };

    /** 自绘轻提示：底部深色胶囊，2s 自动消失，替换系统 Toast。 */
    private void toast(String text) {
        if (toastHost == null) {
            return;
        }
        handler.removeCallbacks(toastHide);
        View old = toastView;
        toastView = null;
        if (old != null) {
            toastHost.removeView(old);
        }
        TextView pill = tv(text, 14, WHITE, false);
        pill.setGravity(Gravity.CENTER);
        pill.setPadding(dp(16), dp(10), dp(16), dp(10));
        pill.setBackground(shape(0xF2111318, 999, 0, 0));
        pill.setMaxWidth(dp(300));
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.WRAP_CONTENT, FrameLayout.LayoutParams.WRAP_CONTENT,
                Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        lp.bottomMargin = dp(88);
        toastHost.addView(pill, lp);
        pill.setAlpha(0f);
        pill.animate().alpha(1f).setDuration(150).start();
        toastView = pill;
        handler.postDelayed(toastHide, 2000);
    }

    private float dpF(float v) {
        return v * getResources().getDisplayMetrics().density;
    }

    private int dp(int v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }
}
