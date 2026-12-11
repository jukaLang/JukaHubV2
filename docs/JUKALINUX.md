# JukaLinux

JukaLinux is the desktop inside JukaHub: a shelf, a Start menu, and apps that
open in windows, several at a time. It is a full-screen overlay, not a JukaHub
scene: while it is up, setup, sign-in, the desktop and its windows own the
pad, keyboard and pointer. Open it from **Start → Tools → JukaLinux**.

After the first setup, **Start JukaLinux at boot** is on. The next JukaHub
start opens JukaLinux's account picker first, even when the device has one
account; choose **Use JukaHub instead** on the sign-in screen to get JukaHub
back and stop that auto-start. Turn it on again from the JukaLinux Start menu
or **Settings → Start JukaLinux at boot**. JukaLinux stays available from
Start → Tools even when auto-start is off.

## Windows

Every app opens in a window with a title bar and three buttons: minimize,
maximize and close. Several windows are open at once and keep working behind
each other: a terminal's command goes on printing, the JukaHub window goes on
playing. Up to twelve can be open.

| To do this | Pad | Mouse | Keyboard |
| --- | --- | --- | --- |
| Give a window the focus | Point at it, **L2** | Click it | **Alt+Tab** |
| Next / previous window | **R1** / **L1** | Click its shelf icon | **Alt+Tab** / **Shift+Alt+Tab** |
| Move a window | Hold **L2** on its title bar, move the left stick | Drag the title bar | — |
| Resize | Hold **L2** on the lower right corner | Drag the corner | — |
| Maximize / restore | **Y**, or **L2** twice on the title bar | Double-click the title bar | **Super+Up** / **Super+Down** |
| Snap to a half | Drop it on the left or right edge | Same | **Super+Left** / **Super+Right** |
| Minimize | The **–** button, or its shelf icon | Same | **Super+Down** |
| Close | The **×** button | Same | **Alt+F4** |
| Window menu | **X** | Right-click the title bar | — |
| Show the desktop | Start → **Show desktop** | Same | **Super+D** |

Dropping a window on the top edge maximizes it; an outline shows where it will
land before you let go. Pulling a maximized or snapped window off its edge
gives it its own size back. **B** never closes a window.

The shelf shows what is open. An app with a window has a mark under its icon,
a longer one while its window is in front. Pressing the icon brings the window
forward, or minimizes it when it is already in front. The Start menu lists the
open windows under the app grid, so a pad can reach any of them: **Menu**,
then **Down**.

## Apps

| App | What it is |
| --- | --- |
| **Files** | A folder browser. Opens text files in the Text Editor and starts `.jlx` apps. **Terminal here** opens a terminal in the folder shown. Each Files window is its own. |
| **Terminal** | Runs commands through the system shell (`sh`, or `cmd.exe` on Windows) and shows their output as it arrives. One command per window; open more terminals to run more at once. |
| **Text Editor** | A plain text editor with a caret, line numbers and **Ctrl+S**. Files up to 512 KB. |
| **Calculator** | Four operations, percent, sign. Types from the keyboard too. |
| **Tasks** | Every open window, every command running in a terminal and every program started from the desktop, each with a button to close or stop it. |
| **Store** | Installs local `.jlx` apps (below). |
| **Settings** | Theme, shelf edge, boot, account, lock. |
| **Camera** | Lists camera devices. Live preview is not connected. |
| **Browser**, **Notes**, **Music**, **Games**, **JukaHub** | JukaHub's own screens, in the JukaHub window. |

### The JukaHub window

JukaHub shows one screen at a time, so all of its screens share one window.
The window shows JukaHub live, scaled to fit. While it has the focus, the
D-pad, the buttons, keys and typing go to JukaHub exactly as they do full
screen; a click inside the picture lands on what is drawn there. **Menu**
still opens JukaLinux's Start menu, and the pointer (left stick, L2, R2) stays
the desktop's, which is how you leave the window with a pad. Music and
downloads keep running whatever the window shows. The **full screen** button
in its title bar hides the desktop and gives JukaHub the whole panel;
Start → Tools → JukaLinux brings the desktop back with its windows as they
were.

### Terminal

The terminal is a line terminal: type a command, press Enter, read the output.
`cd`, `pwd`, `clear` and `exit` are its own; everything else goes to the
shell. **Ctrl+C** or **Stop** ends the running command, **Up**/**Down** walk
the history, **PgUp**/**PgDn** or the right stick scroll back. A command keeps
running while its window is behind another, minimized, or while JukaLinux
itself is hidden; closing the window stops it, and so does quitting JukaHub.
A program that needs a real tty (`vi`, `top`) belongs in JukaHub's own
Terminal.

Enter always runs the line (in the editor: starts a new line), wherever the
pointer happens to be resting. It presses a button instead only when the focus
was walked to that button with the D-pad or the arrow keys.

### Files and the Text Editor

Files starts in your own folder, `data/jukalinux/home/<user>/`, which has a
`Documents` folder. **Up** (or **B**) goes to the parent, **Device** to the SD
card or drive. Copying, moving and deleting stay in JukaHub's own Files. A
folder with more than 3 000 entries shows the first 3 000 and says so.

A new document is saved to `Documents` as `note-<date>-<time>.txt`, or into
the folder Files was showing when **New file** made it. Saving writes beside
the file and renames, and keeps the file's line endings and permissions.
Closing an editor with unsaved text asks once; closing again discards it.
Saving through a link writes the file the link points at. A file that is not
UTF-8 text is not opened, because saving it would damage it. A very long line
is drawn as a window of 320 characters around the caret.

## Controls

| Input | Action |
| --- | --- |
| Left stick | Move the pointer |
| L2 | Left click; hold to drag |
| R2 | Right click: the menu of what is under the pointer |
| Right stick | Scroll the window under the pointer; turn Start's pages |
| D-pad | Move focus inside the focused window (or on the desktop and shelf) |
| A | Press the focused control / the focused key |
| B | Back inside a window (Files: up a folder), close a menu |
| X | The menu of the focused window, icon or shelf |
| Y | Maximize or restore the focused window |
| L1 / R1 | Previous / next window; with none open, turn the shelf's belt |
| Menu | Start, everywhere, including over the JukaHub window. While the desktop is up, Menu is not the voice orb's button. |
| Start | Also opens Start (not while the JukaHub window has the focus) |
| Keyboard | Text into the focused window, arrows/Tab to move, Enter to press, Esc to go back |
| Super | Start; with an arrow, D: window shortcuts (table above) |
| Ctrl+Alt+T | A new terminal |
| F2 | Switch dark/light |

The on-screen keyboard opens with A on a text field. In a window it docks at
the bottom of the screen, shows the text being typed (it may be covering the
field), and has a symbols page (**#+=**) and **Enter**. Its **Done** key
closes it; a physical keyboard types into the same field whether the
on-screen one is open or not.

## Shelf and desktop

The shelf holds the Start button, the pinned apps, anything else that is open,
and the clock. Right-click an icon (or **X** on it) for **Open** / **New
window**, **Close**, and **Pin to the shelf** / **Unpin**. The pins are saved
per device in `state.txt`. Left-click an empty part of the shelf (or its
chevron) for **Bottom**, **Top**, **Left**, **Right**, **Hide taskbar** and
**Taskbar settings**. A hidden shelf leaves a small tab on its edge; click it
or press Menu to bring it back. Windows use the room the shelf leaves.

Up to eight icons sit side by side. More than that become a rotating belt:
the centre icon is largest and the ones beside it step back, and it wraps.
D-pad Left/Right turns the belt while a shelf icon has focus.

Desktop icons fill columns from the top left. Everything is also in Start.

## Setup

Setup is a short wizard:

1. **Welcome** — start, or leave for JukaHub.
2. **Account** — an email ending in `@JukaLang.com` and an account password
   of at least 8 characters. The address only names the account on this
   device; no mail is sent to it. A new account must use this domain, and the
   address is checked only when the account is created.
3. **Your name** — the name shown on the sign-in screen and in Start.
4. **Sign-in** — choose one method:
   - **PIN** — 4 to 8 digits
   - **Pattern** — connect at least 4 dots
   - **Button combo** — press at least 3 of A, B, X, Y, L1, R1; Start finishes
   - **Password** — at least 4 characters
   - **None** — no sign-in secret
5. **Look** — dark by default. **F2** switches the preview to light.

The account password and the sign-in secret are separate. The account password
is stored as a salted hash and is not used to sign in. The windows on the
desktop belong to the user who opened them: when someone else signs in, they
are closed, and text an editor had not saved is kept as
`Documents/unsaved-<date>-<time>.txt` in its owner's folder.

A ringing alarm, the startup lock, the screensaver and the dock take the whole
panel over the desktop, as they do over any JukaHub screen; the desktop is
back when they go.

## Where the data is

Everything is under the app's data folder, in `jukalinux/`:

- `data/jukalinux/state.txt` — setup state, current user, boot choice, shelf
  edge, whether it is hidden, and the pinned apps.
- `data/jukalinux/users.txt` — one JSON user record per line. Secrets are
  salted, iterated SHA-256 hashes; the file never carries a plaintext password,
  PIN, pattern or button combo.
- `data/jukalinux/apps.txt` — installed app files, one path per line.
- `data/jukalinux/apps/` — installed app files.
- `data/jukalinux/store/` — app files the Store offers.
- `data/jukalinux/home/<user>/` — each user's own folder.
- `data/jukalinux/sounds/` — reserved for the user's own boot sound.

On the handheld the data folder is beside the JukaHub binary (`Apps/JukaHub/data`);
on Windows it is the app's `%APPDATA%\JukaHub\data` folder.

## `.jlx` apps and the Store

A **JukaLinux app** is one JSON object in a file ending in `.jlx`:

```json
{
  "name": "My app",
  "version": "1.0",
  "description": "What it does",
  "icon": "apps",
  "scene": "Notes"
}
```

Use `scene` to open a JukaHub screen in the JukaHub window, or `exec` to start
a program:

```json
{
  "name": "My program",
  "version": "1.0",
  "exec": "bin/my-program",
  "args": ["--verbose"],
  "console": true
}
```

- With `"console": true` the program runs in a terminal window of its own and
  its output is shown there; closing the window stops it. Without it the
  program starts on its own; the desktop stays up, and **Tasks** lists the
  program and can end it. On the handheld a program that draws on the screen
  itself will fight JukaHub for the panel: use `console` for command-line
  programs, and JukaHub's own launchers for games.
- An `exec` path may be absolute or relative to the app file; `..` outside
  the app folder is rejected. A relative program is copied with its app file
  by **Install**, including a nested path such as `bin/my-program`.
- The file is capped at 128 KB.
- JukaLinux asks before it starts a program. Only run apps you trust.
- **Store** offers the `.jlx` files in `data/jukalinux/store/`. **Install**
  copies the file and its one relative program to `data/jukalinux/apps/` and
  adds it to `apps.txt`; nothing runs until you open it. The desktop and
  Start show installed apps automatically. A `.jlx` file can also be opened
  from Files.
- The Store is local in this build; it does not download from a catalogue.

## Limits in this build

- **Not run on a handheld or a Windows desktop yet.** The window manager and
  the apps compile, and their host tests pass; they have not run on a TrimUI or
  a Windows desktop. Expect a first device build to need fixes.
- JukaHub's screens share one window; two of them cannot be side by side.
- A scene that reads the sticks itself (a game) also sees the left stick while
  it moves the JukaLinux pointer.
- The JukaHub window needs a renderer that can draw to a texture. Where it
  cannot, the window says so and the full screen button still works.
- Camera has no live preview; the custom boot sound is not connected.
- The Terminal has no tty: full-screen programs do not work in it.
