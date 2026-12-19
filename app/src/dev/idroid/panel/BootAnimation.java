// SPDX-License-Identifier: GPL-3.0-or-later

package dev.idroid.panel;

import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;

/**
 * What the panel shows while iOS is not there yet: Just Safari's own picture, a compass. A blue
 * dial fades and grows in, its twelve ticks appear, and the needle (red north, white south)
 * swings round to point north-east, where it settles and sways a little while iOS boots. The
 * app's icon is the same picture (res/drawable/ic_launcher_*.xml). It replaces iDroid's robot
 * and apple, which a changed version may not show (TRADEMARKS.md).
 *
 * The picture is a function of the time alone and is drawn in its own units: the dial is 200
 * across, its middle at the origin, y grows downwards. PanelView sizes it by WIDTH and centres
 * it between TOP and BOTTOM.
 */
final class BootAnimation {
    /** Seconds after which the picture has settled; from then on it only idles. */
    static final float INTRO = 1.6f;
    /** The width the panel scales to, and how far the picture reaches above and below the origin. */
    static final float WIDTH = 232, TOP = -110, BOTTOM = 110;

    private static final int BLUE = 0xFF1A8CFF, WHITE = 0xFFF5F5F7, RED = 0xFFFF3B30;
    private static final float RADIUS = 100, TICK_IN = 80, TICK_OUT = 92, TICK = 6;
    private static final float DIAL_IN = 0.45f, TICKS_IN = 0.3f, TICKS_DONE = 0.7f;
    private static final float SWING = 0.35f, SWUNG = 1.3f, FROM = -150, TO = 45, SWAY = 4, SWAY_EVERY = 3.2f;

    private final Paint fill = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint stroke = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path north = new Path(), south = new Path();

    BootAnimation() {
        north.moveTo(0, -74);
        north.lineTo(13, 0);
        north.lineTo(-13, 0);
        north.close();
        south.moveTo(0, 74);
        south.lineTo(13, 0);
        south.lineTo(-13, 0);
        south.close();
        stroke.setStyle(Paint.Style.STROKE);
        stroke.setStrokeCap(Paint.Cap.ROUND);
        stroke.setStrokeWidth(TICK);
    }

    /** Draws the picture at `t` seconds, its origin at (cx, cy), `unit` pixels to a unit. */
    void draw(Canvas c, float cx, float cy, float unit, float t) {
        c.save();
        c.translate(cx, cy);
        c.scale(unit, unit);

        float in = cubicOut(seg(t, 0, DIAL_IN));
        fill.setColor(BLUE);
        fill.setAlpha((int) (255 * in));
        c.drawCircle(0, 0, RADIUS * (0.85f + 0.15f * in), fill);

        // The ticks, one after another round the dial from the top.
        stroke.setColor(WHITE);
        for (int i = 0; i < 12; i++) {
            float at = TICKS_IN + (TICKS_DONE - TICKS_IN) * i / 12f;
            float shown = smooth(seg(t, at, at + 0.15f));
            if (shown <= 0) continue;
            stroke.setAlpha((int) (255 * shown));
            float a = TAU * i / 12f, s = sin(a), co = cos(a);
            float outer = i % 3 == 0 ? TICK_OUT : TICK_OUT - 4;
            c.drawLine(s * TICK_IN, -co * TICK_IN, s * outer, -co * outer, stroke);
        }

        // The needle swings round, overshoots a little and settles; then it sways.
        float turn = lerp(FROM, TO, backOut(seg(t, SWING, SWUNG)));
        if (t > INTRO) turn += SWAY * sin(TAU * (t - INTRO) / SWAY_EVERY);
        int needle = (int) (255 * smooth(seg(t, SWING - 0.1f, SWING + 0.15f)));
        c.save();
        c.rotate(turn);
        fill.setColor(RED);
        fill.setAlpha(needle);
        c.drawPath(north, fill);
        fill.setColor(WHITE);
        fill.setAlpha(needle);
        c.drawPath(south, fill);
        c.restore();
        fill.setColor(WHITE);
        fill.setAlpha(needle);
        c.drawCircle(0, 0, 7, fill);
        c.restore();
    }

    // ---- arithmetic ----

    private static final float TAU = (float) (2 * Math.PI);

    private static float sin(float a) {
        return (float) Math.sin(a);
    }

    private static float cos(float a) {
        return (float) Math.cos(a);
    }

    private static float lerp(float a, float b, float u) {
        return a + (b - a) * u;
    }

    /** How far `t` is through [from, to], from 0 to 1. */
    private static float seg(float t, float from, float to) {
        return Math.max(0, Math.min(1, (t - from) / (to - from)));
    }

    private static float smooth(float u) {
        return u * u * (3 - 2 * u);
    }

    private static float cubicOut(float u) {
        return 1 - (1 - u) * (1 - u) * (1 - u);
    }

    /** Arrives fast, overshoots and settles. */
    private static float backOut(float u) {
        float v = u - 1;
        return 1 + v * v * (2.7f * v + 1.7f);
    }
}
