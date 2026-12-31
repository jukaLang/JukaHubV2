package com.example.app;

import android.content.Context;
import android.graphics.Canvas;
import android.view.View;

/* CounterView — a custom View the XML layout names as <com.example.app.CounterView>,
 * so the LayoutInflater builds it from the APK's class loader, with the size the
 * layout's layout_width/layout_height give it. The draw pass calls onDraw for
 * every frame the view is part of, so this counts the frames the app's screen
 * was drawn in. */
public class CounterView extends View {
    public static int draws;

    public CounterView(Context context) {
        super(context);
    }

    @Override
    protected void onDraw(Canvas canvas) {
        draws = draws + 1;
    }
}
