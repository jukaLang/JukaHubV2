"""A Java game APK for the runtime's frame loop, surface and input.

The Activity is an android.app.Activity subclass whose onCreate builds the
four things a Java game needs and this runtime used to answer with no-ops:

  * setContentView(new GameView(this))            -> View.onDraw() each frame
  * SurfaceView.getHolder().addCallback(this)     -> surfaceCreated/Changed
  * Choreographer.postFrameCallback(this)         -> doFrame(nanos) each frame
  * a Thread subclass started with start()        -> run() on a real thread

GameView overrides onDraw(Canvas) and onTouchEvent(MotionEvent); the Activity
overrides onKeyDown. java_game_test.c drives the real AInputQueue and the
frame pump, then reads every counter back through the Java environment.

Dalvik puts a method's parameters in its LAST `ins` registers, so with
Asm(regs, ins, outs) the receiver is v(regs-ins); the low registers are
locals. Every method below keeps that split explicit.
"""

import sys
import zipfile

from mkdex import Asm, Dex, axml_manifest

ACT = "test/GameActivity"
VIEW = "test/GameView"
WORKER = "test/Worker"

# The class_def entries carry DEX *type descriptors* ("Ltest/GameActivity;"),
# not the bare slashed names the field/method id tables use: the runtime's APK
# class index reads the descriptors to tell a Java launcher from a native one,
# and a bare name there leaves it with "the APK has no classes.dex".
ACT_D = "L" + ACT + ";"
VIEW_D = "L" + VIEW + ";"
WORKER_D = "L" + WORKER + ";"
ACTIVITY_D = "Landroid/app/Activity;"
VIEW_CLASS_D = "Landroid/view/View;"
THREAD_D = "Ljava/lang/Thread;"

OBJ = "java/lang/Object"
ACTIVITY = "android/app/Activity"
CONTEXT = "android/content/Context"
SURFACE = "android/view/SurfaceView"
HOLDER = "android/view/SurfaceHolder"
CHOREO = "android/view/Choreographer"
CANVAS = "android/graphics/Canvas"
MOTION = "android/view/MotionEvent"
KEY = "android/view/KeyEvent"

HOLDER_D = "Landroid/view/SurfaceHolder;"
CANVAS_D = "Landroid/graphics/Canvas;"
MOTION_D = "Landroid/view/MotionEvent;"
KEY_D = "Landroid/view/KeyEvent;"
CONTEXT_D = "Landroid/content/Context;"


def game_view(d):
    # GameView.<init>: no super call; the runtime allocates the DEX object and
    # the framework View needs no state this fixture reads.
    init = Asm(1, 1, 0)
    init.return_void()

    # onDraw(Canvas): count the calls, then paint the whole surface.
    # regs=4, ins=2 -> this=v2, canvas=v3.
    draw = Asm(4, 2, 1)
    draw.sget(0, (VIEW, "draws", "I"))
    draw.add8(0, 0, 1)
    draw.sput(0, (VIEW, "draws", "I"))
    draw.const32(0, 0x102030)
    draw.invoke("virtual", (CANVAS, "drawColor", "(I)V"), [3, 0])
    draw.return_void()

    # onTouchEvent(MotionEvent): count and remember the action (1 = UP).
    # regs=5, ins=2 -> this=v3, event=v4.
    touch = Asm(5, 2, 1)
    touch.sget(0, (VIEW, "touches", "I"))
    touch.add8(0, 0, 1)
    touch.sput(0, (VIEW, "touches", "I"))
    touch.invoke("virtual", (MOTION, "getAction", "()I"), [4])
    touch.move_result(0)
    touch.sput(0, (VIEW, "lastAction", "I"))
    touch.const4(0, 1)
    touch.return_(0)

    d.add_class(VIEW_D, VIEW_CLASS_D, 1, [
        ("draws", "I", None),
        ("touches", "I", None),
        ("lastAction", "I", None),
    ], [], [
        ("<init>", "()V", 0x10001, init),
        ("onDraw", "(Landroid/graphics/Canvas;)V", 0x1, draw),
        ("onTouchEvent", "(Landroid/view/MotionEvent;)Z", 0x1, touch),
    ])


def worker(d):
    # Worker extends Thread and only overrides run(); start()/join() come from
    # the framework Thread the runtime implements.
    init = Asm(1, 1, 0)
    init.return_void()

    # regs=2, ins=1 -> this=v1; only a static counter is touched.
    run = Asm(2, 1, 0)
    run.sget(0, (ACT, "workerRuns", "I"))
    run.add8(0, 0, 1)
    run.sput(0, (ACT, "workerRuns", "I"))
    run.return_void()

    d.add_class(WORKER_D, THREAD_D, 1, [], [], [
        ("<init>", "()V", 0x10001, init),
        ("run", "()V", 0x1, run),
    ])


def activity(d):
    init = Asm(1, 1, 0)
    init.return_void()

    # onCreate: content view, surface callback, frame callback, worker thread.
    # regs=10, ins=2 -> this=v8, bundle=v9.
    on_create = Asm(10, 2, 3)
    on_create.newinst("L" + VIEW + ";", 0)
    on_create.invoke("direct", (VIEW, "<init>", "()V"), [0])
    on_create.invoke("virtual", (ACT, "setContentView", "(Landroid/view/View;)V"), [8, 0])

    on_create.newinst("L" + SURFACE + ";", 1)
    on_create.invoke("direct", (SURFACE, "<init>", "(Landroid/content/Context;)V"), [1, 8])
    on_create.invoke("virtual", (SURFACE, "getHolder", "()Landroid/view/SurfaceHolder;"), [1])
    on_create.move_result_object(2)
    on_create.iput_object(2, 8, (ACT, "holder", "Landroid/view/SurfaceHolder;"))
    on_create.invoke("virtual", (HOLDER, "addCallback", "(Landroid/view/SurfaceHolder$Callback;)V"), [2, 8])

    on_create.invoke("static", (CHOREO, "getInstance", "()Landroid/view/Choreographer;"), [])
    on_create.move_result_object(3)
    on_create.invoke("virtual", (CHOREO, "postFrameCallback",
                                 "(Landroid/view/Choreographer$FrameCallback;)V"), [3, 8])

    on_create.newinst("L" + WORKER + ";", 4)
    on_create.invoke("direct", (WORKER, "<init>", "()V"), [4])
    on_create.invoke("virtual", (WORKER, "start", "()V"), [4])
    on_create.invoke("virtual", (WORKER, "join", "()V"), [4])
    on_create.return_void()

    # doFrame(J): count, lock the surface, paint it, post it, repost.
    # regs=8, ins=3 -> this=v5, frameTime=v6/v7.
    do_frame = Asm(8, 3, 1)
    do_frame.sget(0, (ACT, "frames", "I"))
    do_frame.add8(0, 0, 1)
    do_frame.sput(0, (ACT, "frames", "I"))
    do_frame.iget_object(1, 5, (ACT, "holder", "Landroid/view/SurfaceHolder;"))
    do_frame.invoke("virtual", (HOLDER, "lockCanvas", "()Landroid/graphics/Canvas;"), [1])
    do_frame.move_result_object(2)
    do_frame.const32(0, 0x203040)
    do_frame.invoke("virtual", (CANVAS, "drawColor", "(I)V"), [2, 0])
    do_frame.invoke("virtual", (HOLDER, "unlockCanvasAndPost", "(Landroid/graphics/Canvas;)V"), [1, 2])
    # Repost, as every Choreographer game does: the next pump runs this again.
    do_frame.invoke("static", (CHOREO, "getInstance", "()Landroid/view/Choreographer;"), [])
    do_frame.move_result_object(3)
    do_frame.invoke("virtual", (CHOREO, "postFrameCallback",
                                "(Landroid/view/Choreographer$FrameCallback;)V"), [3, 5])
    do_frame.return_void()

    # regs=3, ins=2 -> this=v1, holder=v2.
    surface_created = Asm(3, 2, 0)
    surface_created.sget(0, (ACT, "surfaceCreatedCalls", "I"))
    surface_created.add8(0, 0, 1)
    surface_created.sput(0, (ACT, "surfaceCreatedCalls", "I"))
    surface_created.return_void()

    # regs=6, ins=5 -> this=v1, holder=v2, format=v3, w=v4, h=v5.
    surface_changed = Asm(6, 5, 0)
    surface_changed.sget(0, (ACT, "surfaceChangedCalls", "I"))
    surface_changed.add8(0, 0, 1)
    surface_changed.sput(0, (ACT, "surfaceChangedCalls", "I"))
    surface_changed.return_void()

    # regs=4, ins=3 -> this=v1, keyCode=v2, event=v3.
    on_key_down = Asm(4, 3, 0)
    on_key_down.sput(2, (ACT, "lastKey", "I"))
    on_key_down.const4(0, 1)
    on_key_down.return_(0)

    d.add_class(ACT_D, ACTIVITY_D, 1, [
        ("frames", "I", None),
        ("surfaceCreatedCalls", "I", None),
        ("surfaceChangedCalls", "I", None),
        ("workerRuns", "I", None),
        ("lastKey", "I", None),
    ], [("holder", "Landroid/view/SurfaceHolder;")], [
        ("<init>", "()V", 0x10001, init),
        ("onCreate", "(Landroid/os/Bundle;)V", 0x1, on_create),
        ("doFrame", "(J)V", 0x1, do_frame),
        ("surfaceCreated", "(Landroid/view/SurfaceHolder;)V", 0x1, surface_created),
        ("surfaceChanged", "(Landroid/view/SurfaceHolder;III)V", 0x1, surface_changed),
        ("onKeyDown", "(ILandroid/view/KeyEvent;)Z", 0x1, on_key_down),
    ])


def build():
    d = Dex()
    d.t("[Ljava/lang/Object;")
    d.t("[Ljava/lang/String;")
    game_view(d)
    worker(d)
    activity(d)
    d.finish()
    return d.dex


def main(argv):
    if len(argv) != 2:
        sys.stderr.write("usage: mkdex_game.py OUT.apk\n")
        return 2
    dex = build()
    manifest = axml_manifest("test.GameActivity")
    with zipfile.ZipFile(argv[1], "w", zipfile.ZIP_STORED) as z:
        z.writestr("AndroidManifest.xml", manifest)
        z.writestr("classes.dex", dex)
    print("mkdex_game: %s (%d bytes of classes.dex, %d of AndroidManifest.xml)" %
          (argv[1], len(dex), len(manifest)))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
