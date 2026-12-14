package com.example.listapp;

import android.content.Context;
import android.view.LayoutInflater;
import android.view.View;
import android.view.ViewGroup;
import android.widget.BaseAdapter;
import android.widget.Button;
import android.widget.TextView;

/* RowAdapter — the app's own adapter subclass, written the way a real app's
 * is. javac compiles it and dx turns it into classes.dex, so the runtime's
 * interpreter runs getCount() and getView() here, not a C stand-in.
 *
 * Every row is a new view inflated from res/layout/row.xml with the ListView
 * as its parent, as a notes or settings app writes it; the TextView gets the
 * item's text in code and the Button gets its own click listener, which is
 * the row's clickable child. The counters are read back by the harness to
 * prove which methods ran. */
public class RowAdapter extends BaseAdapter {
    public static final String[] ITEMS = {
        "alpha", "bravo", "charlie", "delta", "echo", "foxtrot",
        "golf", "hotel", "india", "juliet", "kilo", "lima"
    };

    public int getCountCalls;
    public int getViewCalls;

    private final LayoutInflater inflater;

    public RowAdapter(Context context) {
        inflater = LayoutInflater.from(context);
    }

    @Override
    public int getCount() {
        getCountCalls++;
        return ITEMS.length;
    }

    @Override
    public Object getItem(int position) {
        return ITEMS[position];
    }

    @Override
    public long getItemId(int position) {
        return position;
    }

    @Override
    public View getView(int position, View convertView, ViewGroup parent) {
        getViewCalls++;
        View row = inflater.inflate(R.layout.row, parent, false);
        TextView text = (TextView) row.findViewById(R.id.row_text);
        text.setText(ITEMS[position]);
        Button button = (Button) row.findViewById(R.id.row_button);
        button.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                MainActivity.childClicks++;
            }
        });
        return row;
    }
}
