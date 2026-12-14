package com.example.listapp;

import android.app.Activity;
import android.os.Bundle;
import android.view.View;
import android.widget.AdapterView;
import android.widget.ListView;
import android.widget.TextView;

/* MainActivity — the list app's launcher. Its screen is res/layout/main.xml
 * (a title and a ListView), its rows come from RowAdapter (a BaseAdapter
 * subclass interpreted from classes.dex) and each row is res/layout/row.xml.
 *
 * The activity sets the item listener but does not override the key path, so
 * the D-pad reaches the runtime's own ListView scrolling. The harness reads
 * the values below back through JNI after it has tapped, dragged and pressed
 * a key. */
public class MainActivity extends Activity {
    public static int countCalls;      /* RowAdapter.getCount ran       */
    public static int viewCalls;       /* RowAdapter.getView ran        */
    public static int rows;            /* the ListView's child rows     */
    public static int rowClicks;       /* a row's item listener ran     */
    public static int lastPosition;    /* which row was tapped          */
    public static int childClicks;     /* the Button inside row 0 ran   */

    public static String row0Text;     /* the first row's TextView       */
    public static String row1Text;
    public static int rowTextColor;    /* its colour, from the light theme */
    public static int rowHeight;
    public static int rowWidth;
    public static int buttonOffset;    /* the Button's x inside its row  */
    public static int firstVisible;    /* the ListView's first position  */

    public static int listTop;         /* where a touch has to land      */
    public static int listLeft;
    public static int listHeight;
    public static int row0Top;
    public static int row1Y;
    public static int rowX;
    public static int buttonLeft;
    public static int buttonTop;
    public static int buttonRight;
    public static int buttonBottom;

    private static ListView list;
    private static RowAdapter adapter;

    @Override
    public void onCreate(Bundle state) {
        super.onCreate(state);
        setContentView(R.layout.main);
        list = (ListView) findViewById(R.id.list);
        adapter = new RowAdapter(this);
        list.setAdapter(adapter);
        list.setOnItemClickListener(new AdapterView.OnItemClickListener() {
            @Override
            public void onItemClick(AdapterView<?> parent, View view, int position, long id) {
                rowClicks++;
                lastPosition = position;
            }
        });
    }

    /* The harness calls this after every layout: it records what only the real
     * measure and layout pass, the interpreter's getView and the theme can
     * answer. */
    public static void record() {
        countCalls = adapter.getCountCalls;
        viewCalls = adapter.getViewCalls;
        rows = list.getChildCount();
        firstVisible = list.getFirstVisiblePosition();
        listTop = list.getTop();
        listLeft = list.getLeft();
        listHeight = list.getHeight();
        if (rows > 0) {
            View row0 = list.getChildAt(0);
            View row1 = rows > 1 ? list.getChildAt(1) : row0;
            TextView text0 = (TextView) row0.findViewById(R.id.row_text);
            TextView text1 = (TextView) row1.findViewById(R.id.row_text);
            View button = row0.findViewById(R.id.row_button);
            row0Text = text0.getText().toString();
            row1Text = text1.getText().toString();
            rowTextColor = text0.getCurrentTextColor();
            rowHeight = row0.getHeight();
            rowWidth = row0.getWidth();
            buttonOffset = button.getLeft();   /* from the row's left edge */
            row0Top = row0.getTop();
            /* View.getLeft()/getTop() are parent-relative, as on Android. */
            row1Y = listTop + row1.getTop() + row1.getHeight() / 2;
            rowX = listLeft + 24;
            buttonLeft = listLeft + row0.getLeft() + button.getLeft();
            buttonTop = listTop + row0.getTop() + button.getTop();
            buttonRight = buttonLeft + button.getWidth();
            buttonBottom = buttonTop + button.getHeight();
        }
    }

    public static int childCount() {
        return list.getChildCount();
    }
}
