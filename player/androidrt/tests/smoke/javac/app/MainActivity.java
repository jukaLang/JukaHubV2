package com.example.app;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.DialogInterface;
import android.os.Bundle;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.TextView;

/* MainActivity — an ordinary Android app's launcher activity, written the way a
 * real one is: javac compiles it against a real android.jar and dx turns it
 * into classes.dex. Its whole screen comes from the APK's resources:
 * setContentView(R.layout.main) inflates res/layout/main.xml (binary XML)
 * through resources.arsc, and findViewById(R.id.label)/(R.id.tap) find the
 * TextView and the Button the XML declared. onStart and onResume record the
 * lifecycle, and the Button's OnClickListener rewrites the TextView.
 * javac_app_test.c launches it through the runtime and reads every value below
 * back through the JNI layer. */
public class MainActivity extends Activity implements View.OnClickListener {
    public static int lifecycle;   /* 1 onCreate, 2 onStart, 4 onResume */
    public static int sequence;    /* 1, 2, 3: the last callback that ran  */
    public static int intentMain;  /* getIntent().getAction() is MAIN     */
    public static int clicks;      /* the Button's OnClickListener ran    */
    public static int labelWidth;  /* the TextView's laid-out size        */
    public static int labelHeight;
    public static int buttonLeft;  /* where a click has to land           */
    public static int buttonTop;
    public static int buttonRight;
    public static int buttonBottom;
    public static String labelText;
    public static int styledWidth;   /* style="@style/Headline", no size on
                                        the element: Base's 120dp x 24dp */
    public static int styledHeight;
    public static int styledColor;   /* Headline's android:textColor       */
    public static float styledSize;  /* Headline's android:textSize        */
    public static int overriddenWidth;   /* the element's own 40dp x 12dp */
    public static int overriddenHeight;
    public static int themedWidth;   /* ?attr/panelWidth: only the theme has it */
    public static int themedHeight;
    public static int themedColor;   /* the theme's android:textColor           */
    public static int colorsColor;   /* a colour only from the theme            */
    public static int overriddenThemeColor;  /* the element's own colour wins   */
    public static int accentedColor;        /* ?attr/accentColor via a style   */
    public static int accentedWidth;
    public static int accentedHeight;
    public static int frameworkItemHeight;  /* ?android:attr/listPreferredItemHeight */
    public static int frameworkColorColor;  /* ?android:attr/textColorPrimary  */
    public static int frameworkOverrideColor;   /* the element's own colour     */
    public static int frameworkStyledColor;    /* a style's framework parent   */
    public static int plainColor;    /* no colour anywhere: the default style */
    public static int plainLabelColor;   /* via its default style's textAppearance */
    public static float plainLabelSize;  /* TextAppearance.Small's 14sp            */
    public static int plainInputColor;  /* ?editTextColor, the platform default   */
    public static int tapColor;      /* the theme's colour, ahead of it       */
    public static int permCalls;     /* onRequestPermissionsResult ran        */
    public static int permCode;      /* its request code, 7                   */
    public static int permCount;     /* how many permissions came back        */
    public static int permGrant;     /* grantResults[0]: 0 = GRANTED          */
    public static int permCamera;    /* grantResults[1]: -1 = DENIED          */
    public static int dlgShow;       /* the builder's OnShowListener ran      */
    public static int dlgCancel;     /* its OnCancelListener ran              */
    public static int dlgDismiss;    /* its OnDismissListener ran             */
    public static int dlgOrder;      /* 123: show, then cancel, then dismiss  */
    public static int dlgButton;     /* a string-labelled OK ran its listener */

    private static TextView label;
    private static Button button;
    private static TextView styled;
    private static TextView overridden;
    private static TextView themed;
    private static TextView colors;
    private static TextView overriddenTheme;
    private static TextView accented;
    private static TextView frameworkItem;
    private static TextView frameworkColor;
    private static TextView frameworkOverride;
    private static TextView frameworkStyled;
    private static Button plainButton;
    private static TextView plainLabel;
    private static EditText plainInput;

    @Override
    public void onCreate(Bundle state) {
        super.onCreate(state);
        sequence = 1;
        lifecycle = lifecycle | 1;
        if ("android.intent.action.MAIN".equals(getIntent().getAction())) {
            intentMain = 1;
        }
        /* A parentless theme first: this screen's Button has no colour in
         * the element, no style= and no colour in PlainTheme, so it takes
         * its class's default style (Widget.Button) — the platform default
         * #FF000000 rather than the draw pass's white. */
        setTheme(R.style.PlainTheme);
        setContentView(R.layout.plain);
        plainButton = (Button) findViewById(R.id.plainButton);
        plainColor = plainButton.getCurrentTextColor();
        plainLabel = (TextView) findViewById(R.id.plainLabel);
        plainLabelColor = plainLabel.getCurrentTextColor();
        plainLabelSize = plainLabel.getTextSize();
        plainInput = (EditText) findViewById(R.id.plainInput);
        plainInputColor = plainInput.getCurrentTextColor();
        setTheme(R.style.AppTheme);
        setContentView(R.layout.main);
        label = (TextView) findViewById(R.id.label);
        button = (Button) findViewById(R.id.tap);
        styled = (TextView) findViewById(R.id.styled);
        overridden = (TextView) findViewById(R.id.overridden);
        themed = (TextView) findViewById(R.id.themed);
        colors = (TextView) findViewById(R.id.colors);
        overriddenTheme = (TextView) findViewById(R.id.overriddenTheme);
        accented = (TextView) findViewById(R.id.accented);
        frameworkItem = (TextView) findViewById(R.id.frameworkItem);
        frameworkColor = (TextView) findViewById(R.id.frameworkColor);
        frameworkOverride = (TextView) findViewById(R.id.frameworkOverride);
        frameworkStyled = (TextView) findViewById(R.id.frameworkStyled);
        button.setOnClickListener(this);
        /* A first-run permission gate, the way a file app asks for storage:
         * the runtime answers it in onRequestPermissionsResult instead of the
         * app waiting on a screen that never comes back. */
        requestPermissions(new String[] { "android.permission.READ_MEDIA_IMAGES",
                                          "android.permission.CAMERA" }, 7);
        /* The dialog-listener contract: AlertDialog.Builder's own listener
         * setters exist, create() hands them to the dialog, show() runs
         * OnShow after the window is up, and cancel() runs OnCancel before the
         * dismissal's OnDismiss. The show listener cancels, so the window is
         * gone before onCreate returns. */
        AlertDialog.Builder dialog = new AlertDialog.Builder(this);
        dialog.setTitle("Engine dialog");
        dialog.setMessage("dialog listeners");
        dialog.setOnCancelListener(new DialogInterface.OnCancelListener() {
            public void onCancel(DialogInterface d) {
                dlgCancel = 1;
                dlgOrder = dlgOrder * 10 + 2;
            }
        });
        dialog.setOnDismissListener(new DialogInterface.OnDismissListener() {
            public void onDismiss(DialogInterface d) {
                dlgDismiss = 1;
                dlgOrder = dlgOrder * 10 + 3;
            }
        });
        AlertDialog shown = dialog.create();
        /* OnShow is the dialog's own setter (API 1); the builder has no
         * setOnShowListener, so an app that wants it sets it after create(). */
        shown.setOnShowListener(new DialogInterface.OnShowListener() {
            public void onShow(DialogInterface d) {
                dlgShow = 1;
                dlgOrder = dlgOrder * 10 + 1;
                ((AlertDialog) d).cancel();
            }
        });
        shown.show();
    }

    @Override
    public void onRequestPermissionsResult(int code, String[] permissions, int[] results) {
        permCalls = permCalls + 1;
        permCode = code;
        permCount = permissions != null ? permissions.length : -1;
        permGrant = results != null && results.length > 0 ? results[0] : -2;
        permCamera = results != null && results.length > 1 ? results[1] : 2;
    }

    @Override
    protected void onStart() {
        super.onStart();
        sequence = 2;
        lifecycle = lifecycle | 2;
    }

    @Override
    protected void onResume() {
        super.onResume();
        sequence = 3;
        lifecycle = lifecycle | 4;
    }

    @Override
    public void onClick(View v) {
        clicks = clicks + 1;
        label.setText("clicked " + clicks);
    }

    /* The runtime lays the tree out after onResume, so the driver calls this
     * then: it records what only a real measure/layout pass can answer. */
    public static void recordLayout() {
        labelWidth = label.getWidth();
        labelHeight = label.getHeight();
        buttonLeft = button.getLeft();
        buttonTop = button.getTop();
        buttonRight = button.getRight();
        buttonBottom = button.getBottom();
        labelText = label.getText().toString();
        styledWidth = styled.getWidth();
        styledHeight = styled.getHeight();
        styledColor = styled.getCurrentTextColor();
        styledSize = styled.getTextSize();
        overriddenWidth = overridden.getWidth();
        overriddenHeight = overridden.getHeight();
        themedWidth = themed.getWidth();
        themedHeight = themed.getHeight();
        themedColor = themed.getCurrentTextColor();
        colorsColor = colors.getCurrentTextColor();
        overriddenThemeColor = overriddenTheme.getCurrentTextColor();
        accentedColor = accented.getCurrentTextColor();
        accentedWidth = accented.getWidth();
        accentedHeight = accented.getHeight();
        frameworkItemHeight = frameworkItem.getHeight();
        frameworkColorColor = frameworkColor.getCurrentTextColor();
        frameworkOverrideColor = frameworkOverride.getCurrentTextColor();
        frameworkStyledColor = frameworkStyled.getCurrentTextColor();
        tapColor = button.getCurrentTextColor();
    }

    /* The driver calls this after layout: the most common wiring there is,
     * setPositiveButton(CharSequence, listener), must keep its listener and
     * run it when the dialog's own button is pressed. */
    public void openButtonDialog() {
        AlertDialog.Builder dialog = new AlertDialog.Builder(this);
        dialog.setTitle("Engine dialog button");
        dialog.setMessage("press OK");
        dialog.setPositiveButton("OK", new DialogInterface.OnClickListener() {
            public void onClick(DialogInterface d, int which) {
                dlgButton = 1;
            }
        });
        dialog.create().show();
    }

    /* Whether the XML's ids found both views: 1 + 2 when each lookup hit. */
    public static int viewsFound() {
        return (label != null ? 1 : 0) + (button != null ? 2 : 0);
    }

    /* 1 + 2 when findViewById found the two style="@style/Headline" views. */
    public static int styledFound() {
        return (styled != null ? 1 : 0) + (overridden != null ? 2 : 0);
    }

    /* 1 + 2 + 4 + 8 when findViewById found the four views whose values
     * come from the activity's theme. */
    public static int themedFound() {
        return (themed != null ? 1 : 0) + (colors != null ? 2 : 0) +
               (overriddenTheme != null ? 4 : 0) + (accented != null ? 8 : 0);
    }

    /* 1 + 2 + 4 when findViewById found the three views whose values come
     * from the framework theme this app's theme inherits from. */
    public static int frameworkFound() {
        return (frameworkItem != null ? 1 : 0) + (frameworkColor != null ? 2 : 0) +
               (frameworkOverride != null ? 4 : 0) + (frameworkStyled != null ? 8 : 0) +
               (plainButton != null ? 16 : 0) + (plainLabel != null ? 32 : 0) +
               (plainInput != null ? 64 : 0);
    }
}
