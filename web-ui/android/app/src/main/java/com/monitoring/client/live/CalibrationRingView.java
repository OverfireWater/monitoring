package com.monitoring.client.live;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.RectF;
import android.view.View;

/** 云台校准圆环进度：灰轨 + 主色弧，替代系统 ProgressBar。 */
final class CalibrationRingView extends View {
    private static final int TRACK_COLOR = 0xFFE6EAF0;
    private static final int ARC_COLOR = 0xFF0A6CFF;
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final RectF oval = new RectF();
    private int progress;
    private int max = 1;

    CalibrationRingView(Context context) {
        super(context);
    }

    void setMax(int max) {
        this.max = Math.max(1, max);
        invalidate();
    }

    void setProgress(int progress) {
        this.progress = Math.max(0, Math.min(max, progress));
        invalidate();
    }

    @Override
    protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        float stroke = 6f * getResources().getDisplayMetrics().density;
        float inset = stroke / 2f;
        oval.set(inset, inset, getWidth() - inset, getHeight() - inset);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(stroke);
        paint.setStrokeCap(Paint.Cap.ROUND);
        paint.setColor(TRACK_COLOR);
        canvas.drawArc(oval, 0f, 360f, false, paint);
        if (progress > 0) {
            paint.setColor(ARC_COLOR);
            canvas.drawArc(oval, -90f, 360f * progress / max, false, paint);
        }
    }
}
