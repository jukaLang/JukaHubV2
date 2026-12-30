//go:build linux && cgo

package main

// jukalinux_embed_linux.go — X11 embedding for the JukaLinux desktop.
//
// libX11 is opened with dlopen so JukaHub does not need X11 development
// headers or a link-time libX11 dependency (the handheld builds have neither).
// On KMSDRM / mali framebuffers there is no X display and the driver reports
// itself unsupported, so the Package Manager falls back to detached launches.

/*
#cgo LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>

typedef void* (*x_open_fn)(const char*);
typedef int (*x_close_fn)(void*);
typedef unsigned long (*x_root_fn)(void*);
typedef int (*x_query_tree_fn)(void*, unsigned long, unsigned long*, unsigned long*, unsigned long**, unsigned int*);
typedef int (*x_get_prop_fn)(void*, unsigned long, unsigned long, long, long, int, unsigned long, unsigned long*, int*, unsigned long*, unsigned long*, unsigned char**);
typedef int (*x_free_fn)(void*);
typedef unsigned long (*x_atom_fn)(void*, const char*, int);
typedef int (*x_reparent_fn)(void*, unsigned long, unsigned long, int, int);
typedef int (*x_move_resize_fn)(void*, unsigned long, int, int, unsigned int, unsigned int);
typedef int (*x_map_fn)(void*, unsigned long);
typedef int (*x_unmap_fn)(void*, unsigned long);
typedef int (*x_raise_fn)(void*, unsigned long);
typedef int (*x_flush_fn)(void*);
typedef int (*x_sync_fn)(void*, int);
typedef int (*x_focus_fn)(void*, unsigned long, int, unsigned long);
typedef int (*x_delete_prop_fn)(void*, unsigned long, unsigned long);
typedef int (*x_send_event_fn)(void*, unsigned long, int, long, void*);
typedef int (*x_kill_client_fn)(void*, unsigned long);
typedef int (*x_geometry_fn)(void*, unsigned long, unsigned long*, int*, int*, unsigned int*, unsigned int*, unsigned int*, unsigned int*);
typedef int (*x_err_handler_fn)(int (*)(void*, void*));

typedef struct {
	x_open_fn open;
	x_close_fn close;
	x_root_fn root;
	x_query_tree_fn query_tree;
	x_get_prop_fn get_prop;
	x_free_fn free;
	x_atom_fn atom;
	x_reparent_fn reparent;
	x_move_resize_fn move_resize;
	x_map_fn map;
	x_unmap_fn unmap;
	x_raise_fn raise;
	x_flush_fn flush;
	x_sync_fn sync;
	x_focus_fn focus;
	x_delete_prop_fn delete_prop;
	x_send_event_fn send_event;
	x_kill_client_fn kill_client;
	x_geometry_fn geometry;
	x_err_handler_fn set_error_handler;
	unsigned long atom_pid;
	unsigned long atom_wm_state;
	unsigned long atom_net_wm_state;
	unsigned long atom_wm_delete;
} jlx_x11;

static jlx_x11 X = {0};
static int jlx_x11_error = 0;
static int jlx_x11_loaded = 0;

static int jlx_x11_on_error(void *dpy, void *ev) {
	(void)dpy; (void)ev;
	jlx_x11_error = 1;
	return 0;
}

static int jlx_x11_ready(void) {
	if (X.open) return 1;
	if (jlx_x11_loaded) return 0;
	jlx_x11_loaded = 1;
	void *h = dlopen("libX11.so.6", RTLD_LAZY | RTLD_LOCAL);
	if (!h) return 0;
	X.open = (x_open_fn)dlsym(h, "XOpenDisplay");
	X.close = (x_close_fn)dlsym(h, "XCloseDisplay");
	X.root = (x_root_fn)dlsym(h, "XDefaultRootWindow");
	X.query_tree = (x_query_tree_fn)dlsym(h, "XQueryTree");
	X.get_prop = (x_get_prop_fn)dlsym(h, "XGetWindowProperty");
	X.free = (x_free_fn)dlsym(h, "XFree");
	X.atom = (x_atom_fn)dlsym(h, "XInternAtom");
	X.reparent = (x_reparent_fn)dlsym(h, "XReparentWindow");
	X.move_resize = (x_move_resize_fn)dlsym(h, "XMoveResizeWindow");
	X.map = (x_map_fn)dlsym(h, "XMapWindow");
	X.unmap = (x_unmap_fn)dlsym(h, "XUnmapWindow");
	X.raise = (x_raise_fn)dlsym(h, "XRaiseWindow");
	X.flush = (x_flush_fn)dlsym(h, "XFlush");
	X.sync = (x_sync_fn)dlsym(h, "XSync");
	X.focus = (x_focus_fn)dlsym(h, "XSetInputFocus");
	X.delete_prop = (x_delete_prop_fn)dlsym(h, "XDeleteProperty");
	X.send_event = (x_send_event_fn)dlsym(h, "XSendEvent");
	X.kill_client = (x_kill_client_fn)dlsym(h, "XKillClient");
	X.geometry = (x_geometry_fn)dlsym(h, "XGetGeometry");
	X.set_error_handler = (x_err_handler_fn)dlsym(h, "XSetErrorHandler");
	if (!X.open || !X.query_tree || !X.get_prop || !X.atom || !X.reparent ||
	    !X.move_resize || !X.map || !X.unmap || !X.flush || !X.geometry) {
		X.open = NULL;
		return 0;
	}
	if (X.set_error_handler) X.set_error_handler(jlx_x11_on_error);
	return 1;
}

static int jlx_x11_pid(void *dpy, unsigned long win, int *pid) {
	if (!X.get_prop || !X.atom_pid) return 0;
	unsigned long typ = 0, n = 0, after = 0;
	int fmt = 0;
	unsigned char *prop = NULL;
	if (X.get_prop(dpy, win, X.atom_pid, 0, 1, 0, 0, &typ, &fmt, &n, &after, &prop) != 0 || !prop) {
		if (prop) X.free(prop);
		return 0;
	}
	int ok = (fmt == 32 && n >= 1);
	if (ok) *pid = (int)((unsigned long*)prop)[0];
	X.free(prop);
	return ok;
}

static unsigned long jlx_x11_best = 0;
static unsigned long jlx_x11_best_area = 0;

static void jlx_x11_walk(void *dpy, unsigned long win, int depth, const uint64_t *pids, int npids) {
	if (depth > 6) return;
	unsigned long root = 0, parent = 0, *kids = NULL;
	unsigned int nkids = 0;
	if (!X.query_tree(dpy, win, &root, &parent, &kids, &nkids)) return;
	for (unsigned int i = 0; i < nkids; i++) {
		unsigned long w = kids[i];
		int pid = 0;
		if (jlx_x11_pid(dpy, w, &pid)) {
			for (int p = 0; p < npids; p++) {
				if ((int)pids[p] != pid) continue;
				unsigned long r = 0;
				int x = 0, y = 0;
				unsigned int cw = 0, ch = 0, bw = 0, d = 0;
				if (X.geometry(dpy, w, &r, &x, &y, &cw, &ch, &bw, &d) == 0 && cw >= 160 && ch >= 120) {
					unsigned long area = (unsigned long)cw * (unsigned long)ch;
					if (area > jlx_x11_best_area) {
						jlx_x11_best_area = area;
						jlx_x11_best = w;
					}
				}
				break;
			}
		}
		jlx_x11_walk(dpy, w, depth + 1, pids, npids);
	}
	if (kids) X.free(kids);
}

static unsigned long jlx_x11_find(void *dpy, const uint64_t *pids, int npids) {
	if (!dpy || !X.atom_pid || npids <= 0) return 0;
	jlx_x11_best = 0;
	jlx_x11_best_area = 0;
	jlx_x11_walk(dpy, X.root(dpy), 0, pids, npids);
	return jlx_x11_best;
}

static unsigned long jlx_x11_placed_child = 0;
static int jlx_x11_placed_x = -1, jlx_x11_placed_y = -1;
static unsigned int jlx_x11_placed_w = 0, jlx_x11_placed_h = 0;

static int jlx_x11_attach(void *dpy, unsigned long child, unsigned long parent, int x, int y, unsigned int w, unsigned int h) {
	if (!dpy || !child || !parent) return 0;
	jlx_x11_error = 0;
	X.reparent(dpy, child, parent, x, y);
	if (X.delete_prop) {
		X.delete_prop(dpy, child, X.atom_wm_state);
		X.delete_prop(dpy, child, X.atom_net_wm_state);
	}
	X.move_resize(dpy, child, x, y, w, h);
	jlx_x11_placed_child = child;
	jlx_x11_placed_x = x; jlx_x11_placed_y = y;
	jlx_x11_placed_w = w; jlx_x11_placed_h = h;
	X.sync(dpy, 0);
	return jlx_x11_error == 0;
}

static void jlx_x11_place(void *dpy, unsigned long child, int x, int y, unsigned int w, unsigned int h) {
	if (!dpy || !child) return;
	jlx_x11_error = 0;
	if (child != jlx_x11_placed_child || x != jlx_x11_placed_x || y != jlx_x11_placed_y ||
	    w != jlx_x11_placed_w || h != jlx_x11_placed_h) {
		X.move_resize(dpy, child, x, y, w, h);
		jlx_x11_placed_child = child;
		jlx_x11_placed_x = x; jlx_x11_placed_y = y;
		jlx_x11_placed_w = w; jlx_x11_placed_h = h;
	}
	if (X.raise) X.raise(dpy, child);
	X.flush(dpy);
}

static void jlx_x11_show(void *dpy, unsigned long child, int show) {
	if (!dpy || !child) return;
	if (show) X.map(dpy, child);
	else X.unmap(dpy, child);
	X.flush(dpy);
}

static void jlx_x11_focus(void *dpy, unsigned long child, unsigned long parent) {
	if (!dpy) return;
	X.focus(dpy, child ? child : parent, 1, 0);
	X.flush(dpy);
}

typedef struct {
	int type;
	unsigned long serial;
	int send_event;
	void *display;
	unsigned long window;
	unsigned long message_type;
	int format;
	long data[5];
} jlx_x11_client_msg;

static void jlx_x11_close(void *dpy, unsigned long child) {
	if (!dpy || !child) return;
	if (X.send_event && X.atom_wm_delete) {
		jlx_x11_client_msg msg = {0};
		msg.type = 33; // ClientMessage
		msg.send_event = 1;
		msg.display = dpy;
		msg.window = child;
		msg.message_type = X.atom_wm_delete;
		msg.format = 32;
		msg.data[0] = 0; // CurrentTime
		X.send_event(dpy, child, 0, 0, &msg);
		X.flush(dpy);
		return;
	}
	if (X.kill_client) {
		X.kill_client(dpy, child);
		X.flush(dpy);
	}
}

static void jlx_x11_atoms(void *dpy) {
	if (!X.atom) return;
	X.atom_pid = X.atom(dpy, "_NET_WM_PID", 1);
	X.atom_wm_state = X.atom(dpy, "WM_STATE", 1);
	X.atom_net_wm_state = X.atom(dpy, "_NET_WM_STATE", 1);
	X.atom_wm_delete = X.atom(dpy, "WM_DELETE_WINDOW", 1);
}
*/
import "C"

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

var jlxX11Mu sync.Mutex

func init() {
	jlxEmbed = jlxEmbedDriver{
		supported: jlxX11Supported,
		parent:    jlxX11Parent,
		find:      jlxX11Find,
		attach:    jlxX11Attach,
		place:     jlxX11Place,
		show:      jlxX11Show,
		focus:     jlxX11Focus,
		close:     jlxX11Close,
	}
}

func jlxX11Supported() bool {
	return C.jlx_x11_ready() != 0 && os.Getenv("DISPLAY") != ""
}

// jlxDisplayPtr turns the stored Display handle back into a pointer for C. The
// Display is C memory, so the garbage collector never moves it.
func jlxDisplayPtr(dpy uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&dpy))
}

// jlxX11Parent returns the SDL window's X11 window and display.
func jlxX11Parent() (uintptr, uintptr, bool) {
	if mainWindow == nil || C.jlx_x11_ready() == 0 {
		return 0, 0, false
	}
	info, err := mainWindow.GetWMInfo()
	if err != nil || info.Subsystem != sdl.SYSWM_X11 {
		return 0, 0, false
	}
	x11 := info.GetX11Info()
	if x11 == nil || x11.Display == nil || x11.Window == 0 {
		return 0, 0, false
	}
	C.jlx_x11_atoms(x11.Display)
	return uintptr(x11.Window), uintptr(x11.Display), true
}

// jlxX11Find looks for a visible top-level window owned by pid or any of its
// descendant processes (flatpak and wine both start the real GUI in a child).
func jlxX11Find(pid int) (uintptr, bool) {
	if pid <= 0 || C.jlx_x11_ready() == 0 {
		return 0, false
	}
	_, dpy, ok := jlxX11Parent()
	if !ok {
		return 0, false
	}
	pids := jlxProcessTreePIDs(pid)
	if len(pids) == 0 {
		return 0, false
	}
	arr := make([]C.uint64_t, len(pids))
	for i, p := range pids {
		arr[i] = C.uint64_t(p)
	}
	jlxX11Mu.Lock()
	h := C.jlx_x11_find(jlxDisplayPtr(dpy), &arr[0], C.int(len(arr)))
	jlxX11Mu.Unlock()
	return uintptr(h), h != 0
}

func jlxX11Attach(child, parent uintptr, rect sdl.Rect) bool {
	_, dpy, ok := jlxX11Parent()
	if !ok || child == 0 {
		return false
	}
	jlxX11Mu.Lock()
	ok = C.jlx_x11_attach(jlxDisplayPtr(dpy), C.ulong(child), C.ulong(parent), C.int(rect.X), C.int(rect.Y), C.uint(rect.W), C.uint(rect.H)) != 0
	jlxX11Mu.Unlock()
	return ok
}

func jlxX11Place(child, _ uintptr, rect sdl.Rect) {
	_, dpy, ok := jlxX11Parent()
	if !ok || child == 0 {
		return
	}
	jlxX11Mu.Lock()
	C.jlx_x11_place(jlxDisplayPtr(dpy), C.ulong(child), C.int(rect.X), C.int(rect.Y), C.uint(rect.W), C.uint(rect.H))
	jlxX11Mu.Unlock()
}

func jlxX11Show(child uintptr, show bool) {
	_, dpy, ok := jlxX11Parent()
	if !ok || child == 0 {
		return
	}
	flag := C.int(0)
	if show {
		flag = 1
	}
	jlxX11Mu.Lock()
	C.jlx_x11_show(jlxDisplayPtr(dpy), C.ulong(child), flag)
	jlxX11Mu.Unlock()
}

func jlxX11Focus(child, parent uintptr) {
	_, dpy, ok := jlxX11Parent()
	if !ok {
		return
	}
	jlxX11Mu.Lock()
	C.jlx_x11_focus(jlxDisplayPtr(dpy), C.ulong(child), C.ulong(parent))
	jlxX11Mu.Unlock()
}

func jlxX11Close(child uintptr) {
	_, dpy, ok := jlxX11Parent()
	if !ok || child == 0 {
		return
	}
	jlxX11Mu.Lock()
	C.jlx_x11_close(jlxDisplayPtr(dpy), C.ulong(child))
	jlxX11Mu.Unlock()
}

// jlxProcessTreePIDs reads /proc to collect pid and all of its descendants.
func jlxProcessTreePIDs(root int) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return []int{root}
	}
	type stat struct{ pid, ppid int }
	all := make([]stat, 0, len(entries))
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		data, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		// The comm field can contain spaces and parentheses; the fields after
		// its last ')' are: state, ppid, ...
		end := strings.LastIndexByte(string(data), ')')
		if end < 0 {
			continue
		}
		rest := strings.Fields(string(data[end+1:]))
		if len(rest) < 2 {
			continue
		}
		ppid, err := strconv.Atoi(rest[1])
		if err != nil {
			continue
		}
		all = append(all, stat{pid: pid, ppid: ppid})
	}
	out := []int{root}
	for changed := true; changed; {
		changed = false
		for _, s := range all {
			for _, p := range out {
				if s.ppid == p {
					out = append(out, s.pid)
					changed = true
					break
				}
			}
		}
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}
