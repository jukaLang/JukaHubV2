# JukaLinux

JukaLinux is the desktop inside JukaHub: a shelf, a Start menu, and apps that
open in windows, several at a time. It is a full-screen overlay, not a JukaHub
scene: while it is up, setup, sign-in, the desktop and its windows own the
pad, keyboard and pointer. Open it from **Start → Tools → JukaLinux**.

It has two modes: **JukaLinux** and **Evergreen**. Evergreen is the same
desktop in a green skin: a deep forest backdrop, leaf-green icons and brand
mark, its own **Evergreen** theme, and an `@evergreen.com` account domain. It
shares the users, windows and files under `data/jukalinux`, so it is one
desktop in two colours rather than a second install. Open either from
**Start → Tools**: **JukaLinux** or **Evergreen**. The mode used last is saved,
so the boot switch opens the same one next time.

Its look is JukaHub's own: the navy backdrop with a cyan bloom upper left and
the logo's violet lower right, cyan focus, and the two colours running together
as the rule on the shelf, an active window's title bar and the cards. The Start
button and the setup rail carry the JukaHub logo, and the terminal is the
logo's navy with cyan-white output. In JukaLinux, Dark is the default; **F2**
flips quickly between dark and light, and Settings → Theme, the **Themes** app
or Start's **Theme** button opens the full picker: Dark, Light, Midnight, OLED,
Sunset, Evergreen and High Contrast, each shown as a miniature of its own
palette and applied the moment it is pressed. Evergreen is a fixed green skin:
it has no theme picker, and it never changes the theme its user has in
JukaLinux.

It is driven by a pad first. Every control is reached with the D-pad and
pressed with **A**; nothing needs a stick, so a Brick and a Hammer can do
everything a Smart Pro can. A stick or a mouse adds a pointer, and a keyboard
its usual shortcuts.

After the first setup, **Start at boot** is on. The next JukaHub start opens
the account picker of the mode used last — JukaLinux or Evergreen — even when
the device has one account; choose **Use JukaHub instead** on the sign-in
screen to get JukaHub back and stop that auto-start. Turn it on again from the
desktop's Start menu or **Settings → Start at boot**. Either mode stays
available from Start → Tools even when auto-start is off.

## Controls

| Input | Action |
| --- | --- |
| D-pad | Move the focus: inside the focused window, or on the desktop and shelf. Held, it repeats. |
| A | Press the focused control. With the pointer on screen, click what is under the pointer; hold it and move the pointer (left stick) to drag a title bar or an edge of a window. |
| B | Back: close a menu, the clock card or the notification center, leave the keyboard, go up a folder in Files. It never closes a window. With the pointer on screen, right-click what is under the pointer: the same menus and Back inside a window, and a Files row opens its actions. |
| X | The menu of what has the focus: a window's, an icon's, the shelf's; on the clock, the month card. In Start, the menu of the highlighted app or window. With the pointer on screen, the menu of the window, icon or shelf item under the pointer. |
| Y | Maximize or restore the focused window; with none focused, open Settings. With the pointer on screen, maximize or restore the window under the pointer. |
| L1 / R1 | The window switcher. With nothing open they turn the shelf's belt; in Start they turn its pages. |
| L2 / R2 | Page up / down in what the focused window shows: a terminal's output, a list, the editor. With the pointer on screen they are its left and right button instead. |
| Menu | Start, everywhere, including over the JukaHub window. While the desktop is up, Menu is not the voice orb's button. In the notification center it closes the center. |
| Start | Also opens Start (not while the JukaHub window has the focus). On the keyboard it is Enter. |
| Left stick | Brings the pointer out and moves it |
| Right stick | Scrolls the window under the pointer, or the focused one; turns Start's pages |
| Mouse | Point, click, right-click for menus, wheel to scroll, drag title bars and any edge or corner |
| Keyboard | Text into the focused window, arrows/Tab to move, Enter to press, Esc to go back |
| Super | Start; with an arrow or D: window shortcuts (below) |
| Super+Tab | The Task view: every workspace and its windows |
| Super+N | The notification center: open or close it |
| Ctrl+Alt+Left / Right | Previous or next workspace |
| Ctrl+Alt+T | A new terminal |
| F1 | Help: what the buttons and keys of this device do, in one filterable list |
| F2 | Quick switch dark/light (on a Files row: Rename) |
| Alt+F7 / Alt+F8 | Move / Resize the focused window from the keyboard |
| Alt+F9 / Alt+F10 | Minimize / maximize or restore the focused window |
| Super+Shift+3 | Take a screenshot |
| Space (in Files) | Quick Look: preview the selected file or folder. Also in the Files window menu |
| Super+Shift+arrows | Resize the focused window from its lower-right corner: Left and Up smaller, Right and Down larger |

The buttons are the ones Settings → Accessibility gives you: a remapped
button does on the desktop what it does everywhere else in JukaHub, and a
button that is switched off stays off. Menu is the exception: it is read from
the button itself, because it is the one way out of the JukaHub window.

**The pointer** is drawn only while something moves it. Push the left stick,
or move a mouse, and it appears; press the D-pad, or leave it alone for ten
seconds, and it goes. A handheld without sticks never shows one. A stick that
drifts does not bring it out.

**While the pointer is on screen the pad works at the pointer**, as a mouse
would: **A** clicks what is under it (hold A and move the stick to drag a
title bar or a window edge; double-click the title bar to maximize), **B**
right-clicks there, **X** opens the menu of what is there, and **Y** maximizes
or restores the window under it. Pressing A over a desktop icon or a shelf
icon opens that app even when another window (or the JukaHub window) has the
focus, and a click on another window brings that window forward. L2 and R2
still click left and right at the pointer too. A D-pad press puts the pointer
away and goes back to moving the focus.

**The hints** on screen name the controls the device has. A Brick's legend
does not mention a stick; someone typing on a keyboard is shown keys. Pop-up
menus also show the keyboard shortcut at the right of each row that has one.

## Windows

Every app opens in a window with a title bar and three buttons: minimize,
maximize and close. Several windows are open at once and keep working behind
each other: a terminal's command goes on printing, the JukaHub window goes on
playing. Up to twelve can be open.

On a handheld's own screen a new window opens on **exactly half of the work
area**, on the left when that half is free and on the right after it, so two
apps sit side by side without overlapping. There a window can always be made
this narrow: an app whose own smallest width is more than half draws at half
and lays its controls out there. On the Brick (1024×768) that half is 512
pixels:
Settings puts each value under its setting, Files takes a second row of
buttons, and the Terminal puts its buttons under the line. In a PC window and
on a TV new windows float, **centered on the work area with a quiet margin
around them**, so the screen looks balanced; windows no longer cascade away
from the middle.

The backdrop is drawn with a smooth top-to-bottom scrim and a soft vignette
around the panel edges, and floating windows cast a diffuse layered shadow, so
the desktop reads as a natural room-lit surface rather than flat bands.
**Settings → New windows** chooses for you: Auto, Half screen, Maximized or
Floating (Auto is half on a handheld and floating on a PC or TV). A maximized
window still has a size of its own: **Restore size** in its menu (or **Y**)
gives it back.

| To do this | Pad | Mouse | Keyboard |
| --- | --- | --- | --- |
| Switch windows | **L1** / **R1** opens the switcher; **L1**/**R1** and the D-pad move, **A** opens, **B** cancels | Click the window or its shelf task entry | **Alt+Tab** / **Shift+Alt+Tab** opens the switcher; **Tab** / **Shift+Tab** move; let go of **Alt** to open, **Esc** cancels |
| Window menu | **X** | Right-click the title bar | — |
| Move a window | Window menu → **Move**, D-pad, **A**; or hold **A** on the title bar with the pointer on screen and move the left stick | Drag the title bar | **Alt+F7**, arrows, **Enter** |
| Resize | Window menu → **Resize**, D-pad, **A**; **Y** changes the corner; or hold **A** on an edge or corner with the pointer on screen and move the left stick | Drag any edge or corner (also on a snapped or maximized window) | **Super+Shift+Left/Right/Up/Down** directly; or **Alt+F8**, arrows, **Tab** for the corner, **Enter** |
| Maximize / restore | **Y**, or Window menu → **Maximize** / **Restore size** | Double-click the title bar, or drop on the top edge | **Super+Up** / **Super+Down** |
| Snap to a half | Window menu → **Snap left** / **Snap right** | Drop it on the left or right edge | **Super+Left** / **Super+Right** |
| Minimize | Window menu → **Minimize** | The **–** button, its shelf icon, or the focused window's shelf task entry | **Super+Down** |
| Close | Window menu → **Close**, or **X** in the switcher | The **×** button | **Alt+F4** |
| Show the desktop | The switcher's **Desktop** card, or Start → **Show desktop** | Same | **Super+D** |
| To another workspace | Window menu → **Move to next workspace** | — | — |

**The window switcher.** L1 or R1 opens the switcher overlay: one large card
per open window on the workspace, the one used last first, and a card for the
desktop. L1/R1, the D-pad and Tab/Shift+Tab move the highlight and wrap round
both ends; **A** (or **Enter**) opens the highlighted card, which brings that
window forward and restores it if it was minimized; **X** (or **Delete**)
closes the highlighted window and stays for the next; **B** (or **Esc**) leaves
everything as it was, with the focused window unchanged. R1 opens it on the
window used before this one, so R1 then A flips between two windows; L1 opens
it on the last card. From the keyboard, **Alt+Tab** opens the same overlay and
highlights the previous window, **Shift+Alt+Tab** goes backwards to the oldest
window, and **Shift+Tab** steps back while the overlay is up. The focused
window does not change until **Alt** is let go (or the card is confirmed);
**Esc** cancels and leaves the focus where it was. A card says when its window
is running a command or has unsaved changes, and when it is minimized.

**Move and Resize.** Both are in the window menu, and **Alt+F7** / **Alt+F8**
open them from the keyboard. The window gets an outline and a strip that says
what the buttons do and which corner Resize pulls (SE, SW, NW or NE); the
D-pad moves or resizes it a step at a time, **Y** (or **Tab** on a keyboard)
turns the Resize corner, **A** keeps the result, **B** puts it back. The strip
names the keys the player is using: arrows, Tab, Enter and Esc at a keyboard;
the D-pad, Y, A and B on a pad. **Super+Shift+arrows** resize the front window
directly from its lower-right corner: Left and Up make it smaller, Right and
Down make it larger. A maximized window first takes a size it can be moved in.
A window never gets smaller than its app allows, and never leaves the screen.

With a pointer, dropping a window on the top edge maximizes it and an outline
shows where it will land; dropping it on the left or right edge snaps it to
that half. Pulling a maximized or snapped window off its edge gives it its
own size back, and dragging any edge or corner of a maximized or snapped
window resizes it too: it returns to its saved floating rect at that edge on
the first movement, unless the drag only pulls outward against the work area
edge and changes nothing. Every edge
and corner takes a drag 12 pixels wide (26 at a corner), so a pointer moved
by a stick can grab one. The pointer changes to the matching resize arrow over
an edge or corner and lights that edge, so the rim is easy to find. Restoring
a window, whether by **Super+Down**, **Y**, **Restore size** or a
double-click, returns it to the exact size and position it had before it was
maximized or snapped, including after a pointer drag to an edge.

**A file dragged onto the window** is the desktop's: a folder opens **Files** at
that folder, a text file opens the **Text Editor**, and a song, video or picture
opens in the **JukaHub** window, which comes forward to show it. A file nothing
here opens shows the folder that holds it.

The shelf shows what is open. An app with a window has a mark under its icon,
a longer one while its window is in front; the mark mirrors that window's
geometry: full width when it is maximized, and under the left or right half of
the icon when it is snapped there. Pressing the icon brings the window
forward, or minimizes it when it is already in front. Beside the app icons the
shelf also shows **a task entry for every open window** on the workspace, most
recently used first: its app icon and its title, with the accent edge while it
is the focused window. Clicking (or pressing **A** on) a task entry focuses and
raises that window, restoring it from minimized; clicking the entry of the
already-focused window minimizes it. The entries appear when a window opens
and disappear when it closes, and a minimized window keeps its entry. Right-
clicking an entry, or **X** with it focused, opens that window's menu. The Start
menu lists the open windows under the app grid, and the Tasks window and the
switcher's cards name a window's placement (**Maximized**, **Left half**,
**Right half**).

**All apps** sits at the right of the Start menu's Apps heading, with the apps
icon. It opens the All apps window: one searchable list of every app the
desktop knows — its own windows, the `.jlx` apps the Store installed, JukaHub's
screens, and the programs JukaHub's app scanner found on the device. Type in
the field to narrow the list, **A** on a row opens that app, **Enter** opens the
first match, and **Refresh** scans again. A program found on the device starts
detached and is listed in Tasks. The window is one per desktop: pressing the entry again brings it forward.

## Workspaces and the Task view

The desktop has four workspaces. A window belongs to the workspace it was
opened on, and keeps running when another workspace is on screen: a terminal
goes on printing, the JukaHub window goes on playing. The shelf, Start's open
windows and the window switcher show the workspace on screen; the Task view
shows all four.

The four dots in the tray are the workspace switch. The filled dot
is the workspace on screen; **A** on them, a click or **X** opens the **Task
view**. It has a card for each workspace with its windows. **A** on a card goes
to that workspace; **A** on a window goes there and brings it forward; **X**
closes the window; **B** (or Esc) closes the view. **Super+Tab** opens it too.
**Ctrl+Alt+Left/Right** (or **Super+Ctrl+Left/Right**) switch workspace
directly, and round the two ends; **Super+1…4** goes straight to a
workspace. The window menu's **Move to next workspace**
sends a window to the next one; it stays open there.

The workspace and each window's workspace are saved with the session, so a
restart comes back to the same workspace with every window where its owner
left it. A hidden shelf has no tray dots: **A** on its handle brings the shelf
back, and the shelf menu's **Task view** row is there too. Super+Tab always
works.

## Notifications and quick settings

The bell in the tray, beside the workspace dots, is the notification indicator:
it shows how many notifications are unread. **A** on it — with the desktop
focused, so the D-pad can reach the shelf — or **Super+N** anywhere opens the
**notification center** at the right edge. A click on the bell opens it too.
With a window open, **Menu** still opens Start, and its **Notifications** row
opens the center without leaving the pad. Start's **Control Center** row does
the same for the quick-settings panel. The center belongs to the shell, not
to a window, so it is the same on every workspace and survives a workspace
switch.

**Quick settings** at the top are real shell toggles, not a picture of them:

| Toggle | What it changes | Where it is saved |
| --- | --- | --- |
| **Do not disturb** | Stops new popups. Events are still recorded, counted and listed. | The session (`dnd`) |
| **Dark theme** | Switches between the Dark and Light themes. | The signed-in account |
| **Show shelf** | Shows or hides the shelf. | The shell's state file |

Each row shows **On** or **Off**, and the state survives a workspace switch
and a session save and reload. Do not disturb can be turned on before a game
and is still on after a restart. Evergreen owns its fixed green palette, so
it shows the two settings it can change and leaves the theme row out.

Below the toggles is the history, newest first, up to 50 entries. A row names
its source, title and time, with the body, icon and an urgency stripe; an
unread row has a brighter card and an accent source. **A** marks the focused
row read, **X** dismisses it, **Clear all** empties the list, **L1** / **R1**
page the list and **B** (or Esc) closes the center. The unread count falls as
rows are read or dismissed.

A notification that arrives pops up as a **banner** above the shelf at the
right edge for six seconds. A click on it marks it read and opens the center.
Do not disturb suppresses the banner; the row and the unread count stay. The
banners are drawn above the Task view, the shelf and the on-screen keyboard,
and are kept away from JukaHub's own top-right toasts. A hub notification also
stops drawing its old JukaHub toast while the desktop is up, so the same event
is not announced twice — and under Do not disturb it is not announced at all.

The center reads one store. The same store is fed by real events: a shell
failure, a session that was restored, an install that finished, and every
notification JukaHub itself files — downloads, updates and its other messages
— through its single notification writer, and the shell keeps that row's own
source and timestamp. There is no sample list.

The center does not take the keyboard from the front window. While it is open,
typing and the window shortcuts still reach that window; only **Super+N** and
**Esc** belong to the center. The pad drives the center while it is open, and
the front window keeps its own focus for when it closes.

## Typing

**A** on a text field opens the on-screen keyboard. In a window it docks at
the bottom of the screen and the window ends above it, so the line being typed
stays in view. During setup and sign-in the screen shows the field and the
keyboard and nothing else.

| Button | On the keyboard |
| --- | --- |
| D-pad | Move over the keys; every edge wraps round to the other side. Held, it repeats. |
| A | Press the key |
| X | Backspace; held, it goes on deleting |
| Y | Space |
| Start | Enter: run the line, start a new line, go to the next field |
| L1 | Shift |
| R1 | Letters / symbols |
| L2 | In a terminal: Tab, which completes the path |
| B | Put the keyboard away |

These are the same buttons as on JukaHub's own keyboard. A terminal's keyboard
has a row of its own on top: **Tab**, the history (**↑ ↓**), and `~ / - . |
_`, one press each; while a command runs the last key is **Stop**. Setup's
email field has the mode's domain as one key: `@jukalang.com` in JukaLinux,
`@evergreen.com` in Evergreen. A keyboard plugged into the device
types into the same field whether the on-screen one is open or not.

Keys, rows, buttons and bars are sized from the panel and from JukaHub's text
size (Settings → Accessibility → Text size), so a key is never smaller than
its label and a Brick's controls are the same physical size as a Smart Pro's.

## Apps

| App | What it is |
| --- | --- |
| **Files** | A folder browser. Opens pictures in JukaHub's picture viewer, text files in the Text Editor and starts `.jlx` apps. **Terminal here** opens a terminal in the folder shown. Each Files window is its own. |
| **Terminal** | Runs commands through the system shell (`sh`, or `cmd.exe` on Windows) and shows their output as it arrives. One command per window; open more terminals to run more at once. |
| **Text Editor** | A plain text editor with a caret, line numbers and Save. Files up to 512 KB. |
| **Calculator** | Four operations, percent, sign. Types from the keyboard too. Window menu → **History** lists the last ten sums; picking one puts its answer back. |
| **Tasks** | Every open window, every command running in a terminal and every program started from the desktop, each with a button to close or stop it. |
| **Store** | Installs local `.jlx` apps (below). |
| **Package Manager** | Finds, installs, updates, removes and launches Linux desktop software from one searchable, categorized list (Flatpak, apt, Wine and the handheld's own apt). LibreOffice and Notepad++ are at the top; GUI apps open inside centered JukaLinux windows. Opens `.flatpak`, `.deb`, `.exe` and `.msi` files. |
| **Settings** | Theme and Accent (JukaLinux only), Wallpaper, Wallpaper gallery, how new windows open, shelf edge, boot, account, lock. **About** shows what the desktop cost the last time it was left alone for a minute. |
| **Themes** | The look of the desktop, its shelf and every window. Seven palettes, each with a live miniature; **A** applies one at once. JukaLinux only: Evergreen is a fixed green skin. |
| **Wallpapers** | The shipped desktop backgrounds as a grid of live previews: Auto, Plain and the eight bundled pictures. **A** applies one at once and saves it. Also in **Settings → Wallpaper gallery**. |
| **Camera** | Shows a live picture from a camera on `/dev/video*`. **Next camera** switches, **Capture** saves a JPEG in `Pictures`. |
| **All apps** | Every app the desktop knows, in one searchable list; opened from the Start menu's **All apps** entry. Each row says where the app comes from (This device, Installed, JukaHub, Built-in). **Refresh** scans again. Type a sum (`2+3*4`) and the first row is its answer; it opens Calculator. |
| **Help** | The controls this device has, in one filterable list: the desktop, windows, workspaces, typing, the terminal and Files. A row a device cannot use — a stick's rows on a Brick, the keyboard's shortcuts with no keyboard — is left out. Opens from Start, All apps, the top-bar and desktop menus, or **F1**. |
| **Browser**, **Notes**, **Music**, **Games**, **JukaHub** | JukaHub's own screens, in the JukaHub window. |

**Camera** finds the cameras on `/dev/video*` and shows the first one's live
picture. **Next camera** switches when there is more than one, **Rescan** looks
again, and **Capture** saves the newest picture as a JPEG in
`home/<user>/Pictures/`. Scanning for devices, opening a camera, choosing its
format, starting and stopping its stream, and releasing the device all run on
worker goroutines, so a slow or hung scan, open or stop never stops the
desktop drawing. While a scan runs, the preview shows **Scanning for
cameras…**; until a real frame arrives it shows **Opening the camera…** or
**Starting the camera…**; while an old device is being released it shows
**Stopping the camera…**. The camera is live only after that first frame. A
scan result that arrives after the window closes, JukaLinux shuts down, or a
newer Rescan or device switch is discarded without opening a device. The
device is stopped while its window is minimized, on another workspace or
behind a maximized window, so a camera that cannot be seen costs no frames.
Closing the window or JukaLinux releases the device in the background without
waiting for a hung scan or stop. When a live camera stops or is unplugged, the
Camera reopens it by itself while the window is visible, waiting 1 second at
first and then longer between attempts, up to 30 seconds, with **Camera not
available** shown in between. A stopped, hidden or closed camera never retries
by itself, and a camera that has produced no picture for 5 seconds waits for
**Rescan**. On Windows the device list is empty in this build.

### Themes

The **Themes** window lists the seven looks with a miniature of each: its
backdrop, a window's raised surface and the accent rule that runs through the
shelf and title bars. **A** applies the theme to the whole desktop at once,
and the choice is saved on the signed-in account; the window stays open so
the next look can be tried straight away.

| Theme | What it changes |
| --- | --- |
| **Dark** | The default: JukaHub's navy, cyan focus and violet bloom. |
| **Light** | Cool daylight paper, with a deeper cyan and the same violet. |
| **Midnight** | A deeper blue-violet night, quieter in a dim room. |
| **OLED** | True black for an OLED panel; the focus stays bright cyan. |
| **Sunset** | Warm plum and coral, a softer dark for a lamp-lit room. |
| **Evergreen** | Deep forest green with leaf-green icons, the Evergreen mode's own look. |
| **High Contrast** | Pure black and white with a yellow focus, for the sharpest edge and easier reading. Its wallpaper drops the blooms and diagonals. |

**F2** keeps the quick dark/light flip for a keyboard in JukaLinux. Setup's
**Look** step shows the same miniature and walks all seven with **Next theme**;
Evergreen's setup skips that step. Every theme keeps the same layout, controls
and text sizes; only the colours change, so a theme can be changed while
windows are open. In Evergreen, F2 and Start's theme row say that the skin
stays green instead.

### The JukaHub window

JukaHub shows one screen at a time, so all of its screens share one window.
The window shows JukaHub live, scaled to fit. While it has the focus, the
D-pad, the buttons, keys and typing go to JukaHub exactly as they do full
screen; a click inside the picture lands on what is drawn there. **Menu**
still opens JukaLinux's Start menu, which is how you leave the window with a
pad. Music and downloads keep running whatever the window shows. The **full
screen** button in its title bar (and **Full screen** in its menu) hides the
desktop and gives JukaHub the whole panel; Start → Tools → JukaLinux brings
the desktop back with its windows as they were.

### Terminal

The terminal is a line terminal: type a command, press Enter, read the output.
`cd`, `pwd`, `clear`, `help` and `exit` are its own; everything else goes to
the shell. A command keeps running while its window is behind another,
minimized, or while JukaLinux itself is hidden. Closing a window with a
command running asks once, like an editor with unsaved text — **Close again
to stop it** — and quitting JukaHub stops it without asking. A program that
needs a real tty (`vi`, `top`) belongs in JukaHub's own Terminal.

| To do this | Pad | Keyboard |
| --- | --- | --- |
| Type a command | **A** on the line, then the keyboard | Just type |
| Run it | **Start** while the keyboard is up, or the **Run** button | **Enter** |
| Stop it | The **Stop** button beside the line, the window menu, or the keyboard's **Stop** key | **Ctrl+C** |
| An earlier command | **History** beside the line (the last ten, newest first), or the keyboard's **↑ ↓** | **Up** / **Down** |
| Finish a path | The keyboard's **Tab** key, or **L2** | **Tab** |
| Read back | **Up** from the line walks into the output: Up/Down scroll a line, Left/Right a page, **B** comes back. **L2** / **R2** page from anywhere. | **PgUp** / **PgDn** |
| Clear | **Clear** beside the line | **Ctrl+L** |

Picking a command from History puts it on the line to be changed or run; the
pick does not run it. Tab finishes the word being typed as a path: one match
is completed (a folder keeps its `/` for the next Tab), several are completed
as far as they agree, and when that adds nothing they are listed in the
output. A space in a name is written `\ `. The first word of a line also
completes to the terminal's own commands. Paths are completed as written with
`/`, on Windows too.

Output is drawn at most ten times a second however fast it arrives, and not at
all while its window is minimized or behind a maximized one; nothing is lost.

Enter always runs the line (in the editor: starts a new line), wherever the
pointer happens to be resting. It presses a button instead only when the focus
was walked to that button with the D-pad or the arrow keys.

### Files and the Text Editor

Files starts in your own folder, `data/jukalinux/home/<user>/`, which has a
`Documents` folder. **Up** (or **B**) goes to the parent, **Device** to the SD
card or drive. **New folder** (in the toolbar or the window menu) makes a
folder — `New folder 2` when the first name is taken — lists it and puts the
focus on it. A folder with more than 3 000 entries shows the first
3 000 and says so.

**Filter** (toolbar button or **Ctrl+F**) puts a search field in the path
bar: type a name and the list narrows to the entries whose name holds every
word typed, with a `matches/total` count at its right. **Enter** on the
field opens the first match, **Esc** or **B** clears it (the next **B** goes
up a folder as usual), the field's cross clears the words but keeps the
field, and going to another folder clears it. When nothing matches, the
list offers **Clear the filter** so a pad need not reach the field. The
**Sort** toolbar button cycles the order through by name, by size (largest
first) and by newest first, saying which it chose; folders stay first in
every order, and the focused file keeps the focus when the list re-sorts.
Neither the filter nor the order is remembered when the window closes.

The focused row has its own actions: **X** opens the window menu, and its
**Actions** row opens the entry menu with **Restore** (in Trash), **Rename**,
**Copy**, **Cut**, **Paste** and **Delete**. The keyboard shortcuts are **F2**
for Rename, **Ctrl+C**, **Ctrl+X** and **Ctrl+V**, and **Delete** for Delete.
**Rename** puts a field in the path bar with the old name; the first letter
replaces it, **Enter** or the keyboard's **Start** keeps the new name, and
**B** or **Esc** puts it back. **Copy** and **Cut** put one item on the
desktop's clipboard, so they work across Files windows and folders. A copy
of a folder includes its subfolders; a name already in the folder gets
` 2`, ` 3` and so on, and a copy into itself is refused. **Cut** then
**Paste** moves the item and refuses to overwrite a name that is already
there. **Delete** moves the item to the user's Trash
(`home/<user>/.local/share/Trash/`) with its original path recorded; the
shelf's **Trash** opens it, **Restore** puts it back where it came from
without overwriting a file in the way, and **Empty Trash** clears it. Multi-
select and progress for large copies stay in JukaHub's own Files; the
**Open with JukaHub** toolbar button and the default action for files with no
viewer of their own open it. A picture (`.png`, `.jpg`, `.jpeg`, `.bmp`,
`.gif` or `.webp`) opens in JukaHub's picture viewer, in the JukaHub window,
which comes forward to show it; the Text Editor's 512 KB limit does not apply
to a picture.

A new document is saved to `Documents` as `note-<date>-<time>.txt`, or into
the folder Files was showing when **New file** made it. Saving writes beside
the file and renames, and keeps the file's line endings and permissions.
**Save** is a button, a row of the window menu and **Ctrl+S**. Closing an
editor with unsaved text asks once; closing again discards it. Saving through
a link writes the file the link points at. A file that is not UTF-8 text is
not opened, because saving it would damage it. A very long line is drawn as a
window of 320 characters around the caret.

## Picking up where you left off

A handheld is put down mid-thought, and its battery runs flat without asking.
So what is open is kept:

- **Windows.** Which are open, where they sit and which had the focus, per
  user. Files comes back in its folder; a terminal in its folder, with its
  history and the line that was being typed; an editor with its file and its
  caret.
- **Unsaved text.** An editor's unsaved text is written to a draft two
  seconds after typing stops, and every ten seconds while it does not. It
  comes back as unsaved text over the same file. The file on the card is only
  ever changed by **Save**; the status line says `changed, draft kept` once
  the draft has it.
- **Nothing is run again.** A restored terminal says so: `Restored after a
  restart. Nothing was run again.` A command that was running when the device
  went off is gone; its line is in the history.

Everything is written when the desktop is closed, when another user signs in,
when JukaHub quits, and when the battery gets low. Another user signing in
finds their own windows, and yours are back when you sign in again.

**Low battery.** When JukaHub's header would turn red (below 15 % unless you
picked a level in Settings → Power & battery), the desktop says so once and
writes everything down at once; at the "plug in now" level it does both again.

**Sleep.** After a sleep, or after a game had the screen, nothing is held: a
trigger, a drag or a repeating key that was down when the device went to sleep
is let go, and the pointer is where it was.

## Shelf and desktop

The shelf holds the Start button, the pinned apps, anything else that is open,
and the tray: the Wi-Fi meter (on a handheld), the battery, the clock and the
date, in the clock format and language JukaHub uses, and the four workspace
dots at its left. The battery turns red when it is low and green on the
charger. At the bottom it is arranged like a macOS desktop: the Start mark
sits at the left, the app icons float in a centered glass Dock, and the status
tray sits in its own glass capsule at the right, with the wallpaper visible
behind them.

**Wallpaper.** **Settings → Wallpaper gallery** or the **Wallpapers** app opens
the shipped backgrounds as a grid of live previews: Auto, Plain, and the eight
bundled pictures. **A** applies a background at once and saves it. Auto
follows the theme, so Dark starts on Midnight Aurora; **Settings → Wallpaper**
still cycles the choices without opening the gallery.

**Global top bar.** A macOS-style menu bar sits at the top of the desktop, also
when the shelf is on another edge. At the left, the JukaHub mark opens the
desktop menu: **Control Center**, **Wallpaper gallery**, **Next wallpaper**,
**Notifications**, **Mission Control**, **Show desktop**, **Settings** and
**Lock**. Next to it is the active app or window title; pressing it (**A** or a
click) opens that window's own menu, or the desktop menu when no window is in
front. At the right are the notification bell with its unread badge, the
**Control Center** button with the two-slider mark, and the clock. The clock
opens the same month card as the shelf clock. The bar takes its own strip at
the top: windows and desktop widgets stay under it, and a top-docked shelf
sits just below it.

**Control Center.** Press **Super+Shift+C**, **A** on the top bar's **Control
Center** button, or a click on it, to open the quick-settings panel below the
bar. With a window in front, the D-pad stays in that window: **Menu** opens
Start, and Start's **Control Center** row opens the panel without leaving the
window. The four tiles are **Appearance** (or **Show shelf** in Evergreen),
**Do not disturb**, **Sound** (mute and unmute) and **Display** (dim and
restore); **A** toggles the focused tile. The **Wallpaper** row shows the
current background and opens the Wallpapers gallery; the **Notifications** row
shows the unread count and opens the notification center. **Lock** locks the
session and **Settings** opens Settings. **B**, **Select**, **Esc**, a click
outside the panel or **Super+Shift+C** closes it. The D-pad moves between the
panel's controls and **A** presses them; a pointer click works too. Only one
panel is open at a time: opening Start, a menu, the clock card, the
notification center or Mission Control closes Control Center.

**The clock.** The clock and the date are one control: **A** on them, a click
or **X** opens the month card. It shows the month and year, today's full date
and a grid with today marked; the two arrows turn the months, **Today** comes
back to this one, and **B**, its **Close** button or a press outside the card
puts it away. The card reads the calendar, in the interface language's own
weekday initials and month name; the synced events stay in JukaHub's own
clock.

**X** on an icon (or a right-click) opens **Open** / **New window**,
**Close**, and **Pin to the shelf** / **Unpin**. A right-click (or **B** with
the pointer on screen) on a row of Files opens that item's **Actions** menu —
**Rename**, **Copy**, **Cut**, **Paste** and **Delete** — instead of going up a
folder. The read-only widget and now-playing strips on the desktop keep
clicks from reaching the desktop icons behind them. The pins are saved per device
in `state.txt`. The shelf's own menu has **Bottom**, **Top**, **Left**,
**Right**, **Hide taskbar** and **Taskbar settings**: **A** on its chevron,
**X** on the chevron or the Start button, or a click on an empty part of it.
A hidden shelf leaves a small tab on its edge; press the tab to bring the
shelf back. Menu shows it for as long as Start is open. Windows use the room
the shelf leaves.

**The desktop's menu.** A right click on the bare desktop (not on an icon or
the shelf) opens the desktop's own menu: **New terminal**, **Files**, **Next
theme**, **Desktop settings**, **Show desktop** and **Lock**. The shelf's strip
keeps the shelf's menu, and a right click on the clock opens the clock card.
The menu is the pointer's: everything it does is also reachable without one,
through Start or the app the row opens (Next theme is in Themes).

Up to eight icons sit side by side. More than that become a rotating belt:
the centre icon is largest and the ones beside it step back, and it wraps.
D-pad Left/Right turns the belt while a shelf icon has focus.

Desktop icons fill columns from the top left. Everything is also in Start.
Under a maximized window the desktop's icons are not drawn at all.

## Battery and speed

A desktop left alone is still. Its picture is drawn again only when something
on it changes: a press, a line of output, a notice coming or going, the
clock's minute. In between, JukaHub's still-frame gate (the one that keeps an
idle Home cheap) puts the kept picture back on the panel once a second and
lets the main loop sleep, whatever JukaHub screen is under the desktop. What
keeps the frames coming is what moves by itself: a command printing or
counting its seconds, a window being dragged, a held key, the Tasks list, a
live camera (or one still opening, starting or stopping), and JukaHub live in
its window. A terminal that cannot be seen costs no
frames. Whatever keeps an idle Home awake keeps the desktop awake too: music
playing, a video, a screen being shared.

JukaHub's own screen is not drawn under the desktop, which covers it. A window
wholly behind a maximized one is not drawn either.

**Settings → About** shows the last measurement: how many frames were put on
the panel in a minute the desktop was left alone, how many of them had to be
drawn, and on the handheld JukaHub's share of the CPU. The same line goes to
the log as `desktop left alone: …`.

## Setup

Setup is a short wizard:

1. **Welcome** — start, or leave for JukaHub.
2. **Account** — an email ending in `@JukaLang.com` (or `@Evergreen.com` in Evergreen) and an account password
   of at least 8 characters. The address only names the account on this
   device; no mail is sent to it. A new account must use this domain, and the
   address is checked only when the account is created.
3. **Your name** — the name shown on the sign-in screen and in Start.
4. **Sign-in** — choose one method:
   - **PIN** — 4 to 8 digits; **X** deletes the last one
   - **Pattern** — connect at least 4 dots; **A** adds, **X** takes one back
   - **Button combo** — press at least 3 of A, B, X, Y, L1, R1 while the
     highlight is on the row of buttons; the D-pad leaves the row, and off it
     the buttons are the buttons they always are
   - **Password** — at least 4 characters
   - **None** — no sign-in secret
5. **Look** (JukaLinux only) — dark by default. **Next theme** walks the seven
   looks and the miniature shows each one; the choice can be changed later in
   Themes. Evergreen's setup skips this step: its green skin is the mode.

The Welcome step also has a **Quick start** button. It starts the Quick start
variant: the account email is the generated `you@<mode domain>` (so the email
and password still work), the name comes from the email, the sign-in is a
4-digit PIN, and the **Your name** and **Look** steps are skipped. The full
flow is Custom.

**Start** goes on from the PIN, the pattern and the combo.

The account password and the sign-in secret are separate. The account password
is stored as a salted hash and is not used to sign in. The windows on the
desktop belong to the user who opened them: when someone else signs in, they
are put away with their session and come back when their owner signs in again.
Text an editor had not saved is kept in its draft; only if the draft cannot be
written is it saved as `Documents/unsaved-<date>-<time>.txt` in its owner's
folder instead.

A ringing alarm, the startup lock, the screensaver and the dock take the whole
panel over the desktop, as they do over any JukaHub screen; the desktop is
back when they go. JukaHub's own toasts (a finished download, a keyboard
plugged in) are shown over the desktop.

## Where the data is

Everything is under the app's data folder, in `jukalinux/`:

- `data/jukalinux/state.txt` — setup state, current user, boot choice, shelf
  edge, whether it is hidden, the pinned apps, and how new windows open
  (`maximize=half`, `on` or `off`; absent for Auto).
- `data/jukalinux/users.txt` — one JSON user record per line. Secrets are
  salted, iterated SHA-256 hashes; the file never carries a plaintext password,
  PIN, pattern or button combo.
- `data/jukalinux/sessions/<user>.json` — that user's open windows. It is
  written for JukaHub's own user only (0600) where the file system keeps
  permissions; an SD card's FAT does not. A terminal's history can hold what
  was typed into it.
- `data/jukalinux/sessions/<user>/` — one draft per editor with unsaved text.
  A draft goes when its text is saved or thrown away.
- `data/jukalinux/apps.txt` — installed app files, one path per line.
- `data/jukalinux/apps/` — installed app files.
- `data/jukalinux/store/` — app files the Store offers.
- `data/jukalinux/home/<user>/` — each user's own folder, with `Documents`,
  `Pictures` (made when Camera saves a photo) and `.local/share/Trash/`
  (where Files' Delete puts items).
- `data/jukalinux/sounds/` — reserved for the user's own boot sound.

On the handheld the data folder is beside the JukaHub binary (`Apps/JukaHub/data`);
on Windows it is the app's `%APPDATA%\JukaHub\data` folder. JukaLinux is part
of JukaHub: a folder on the SD card. It does not touch the firmware.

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

## Package Manager, Flatpak and Windows programs

**Package Manager** (`Start → All apps → Package Manager`) is the desktop's
software manager. Its catalog covers office, editor, graphics, media, internet
and command-line programs, with search, a category filter, **Refresh** (updates
the package lists), **Check updates**, **Update all**, **Install file**, **Log**,
one-press **Install / Update / Launch** per row and **Remove** in the detail
strip. The detail strip shows the active job's live output and a **Cancel**
button; only one package job runs at a time.

Every job is appended to `data/jukalinux/packages.log`, readable from the
**Log** button even after a restart. Before an install the manager checks free
space against the program's size (download plus unpack room), and **Remove**
also deletes the `.jlx` shortcut so Start and All apps stay in step.
**Check updates** looks at Flathub, apt (`apt-get -s upgrade`, no root needed)
and the latest Notepad++ release from GitHub.

For each program the manager picks the backend this device actually has:

- **Flatpak (Flathub)** for desktop apps such as LibreOffice
  (`org.libreoffice.LibreOffice`), Firefox, GIMP, VLC and Krita.
- **apt** (non-interactive, through `sudo -n` when not root) as the fallback
  for the same programs, and for native tools such as Python 3, git and htop.
  A launcher script gives LibreOffice a writable `HOME` and the GTK toolkit,
  so it does not hit a read-only profile folder on a handheld.
- **Wine through JukaHub's own Windows runtime** (`wine_runtime.go`,
  `wine_prefix.go`): Box64 + Wine 10.0 on an ARM64 handheld, Wine on an x86-64
  PC, with the shared Windows folder that works on exFAT/FAT cards. For
  **Notepad++** it resolves the current official x64 installer from GitHub,
  installs it silently, records its version for update checks, and writes a
  launcher carrying the runtime's exact environment (Box64, WINEPREFIX,
  compatibility settings, and DXVK when Windows Apps installed it and this
  device's Vulkan can run it), rewritten at every start. The Package Manager's
  header shows the DXVK in use.
- **Handheld apt** (`linuxpkg_*.go`) for command-line tools on a TrimUI.

Installed programs appear in Start and All apps and launch in a **JukaLinux
window**: on an X11 display the native window is reparented into the body of a
centered, movable desktop window (the same title bar, move, resize, minimize,
maximize and close as any other window). Start, menus, the notification center
and the Task view hide the native window while they are up so they stay on top;
choose **Menu** to get back to the desktop. On a display without X11 (the
handheld's KMSDRM/mali framebuffer) JukaLinux parks itself so Windows apps can
take the display, and **Start → Tools → JukaLinux** returns.

Dropping or opening a `.flatpak`, `.deb`, `.exe` or `.msi` file installs it
through the same Package Manager job and log.

## For developers

The desktop is `player/jukalinux*.go`:

| File | What is in it |
| --- | --- |
| `jukalinux.go` | The shell's state, text and hit helpers, Start, the frame |
| `jukalinux_metrics.go` | Every size, from the panel and the text size; what the device has |
| `jukalinux_wm.go` | Windows: the stack, moving, resizing, snapping, menus |
| `jukalinux_pad.go` | The window switcher, Move and Resize, when the pointer shows |
| `jukalinux_input.go` | Pad, keyboard, mouse and stick routing; the tick |
| `jukalinux_keys.go` | The on-screen keyboard |
| `jukalinux_session.go` | Sessions and drafts, the still-frame answer, the idle meter, the battery notice |
| `jukalinux_shelf.go` | The shelf, the tray, desktop icons, the app list |
| `jukalinux_term.go`, `_files.go`, `_apps.go`, `_view.go`, `_installer*.go` | The apps |
| `jukalinux_help.go` | The Help window: the controls this device has, in one filterable list |
| `jukalinux_pkg.go`, `_pkg_ui.go`, `_pkg_runtime.go`, `_pkg_free_*.go` | The Package Manager catalog, backends, jobs, update checks and window |
| `jukalinux_embed.go`, `_embed_linux.go`, `_embed_other.go` | Embedding native Linux windows inside desktop windows |
| `jukalinux_setup.go`, `_store.go` | Setup and sign-in; users, state and app files on disk |

**Sizes.** No screen draws at a fixed pixel. A size is written for the
reference panel (the Smart Pro: 1280×720 on 4.96", 296 pixels per inch) and
scaled by the panel's density with `jlxS`, so it is the same number of
millimetres on a Brick (400 pixels per inch). A box that holds text takes its
height from the font's own line height, after the legibility floor and the
accessibility text size (`jlxM()`: `titleH`, `rowH`, `btnH`, `keyH`, `bar`, …).
Text is drawn in the design scale's five roles through `jlxFont`; on a panel
so dense that a role would be less than 0.7 of its size on the reference
panel, the next role up is drawn instead. A PC window, a TV and a panel
nobody has measured are density 1.

**Tests.** `player/jukalinux_test.go`, with the desktop's own surfaces — the
tray clock's month card, the desktop menu and New folder — in
`player/jukalinux_desktop_test.go`. `TestJukaLinuxWholeShellWithAPadOnly`
drives the desktop from first run to an empty desktop with pad buttons only,
on a Brick's and a Smart Pro's layout. `TestJukaLinuxEveryScreenFitsEveryPanel`
draws every screen at 1280×720 and 1024×768, at the default and the largest
text size, and checks that nothing is off the panel and no two controls of a
window overlap. With `JLX_SHOTS` set to a folder it also writes each frame
there as a PNG:

```sh
cd player
JLX_SHOTS=/tmp/jukalinux-shots go test -count=1 -run TestJukaLinuxEveryScreenFitsEveryPanel .
```

`TestJukaLinuxBrickHalfWindowsSitSideBySide` opens Settings, Files and the
Terminal on the Brick's 512-pixel half and checks that every control stays
inside its own window, that the Terminal keeps its line and all three of its
buttons, and that a resize stops at the middle. A test pins the device with
`jlxTestPanel` (canvas, diagonal, handheld, sticks); without it the layout
would be the test machine's.

## Limits in this build

- The JukaLinux desktop is now part of the Device Check: the JukaLinux step
  opens the desktop and checks the focus ring, half windows, keyboard, a
  forced close, session restore and idle frame cost.
- JukaHub's screens share one window; two of them cannot be side by side.
- A scene that reads the sticks itself (a game) also sees the left stick while
  it moves the JukaLinux pointer.
- The JukaHub window needs a renderer that can draw to a texture. Where it
  cannot, the window says so and the full screen button still works.
- Camera live preview reads Linux `/dev/video*` devices. Windows has no
  camera list in this build, and a device that is busy, unsupported or stops
  sending pictures shows its error instead of a picture. A scan, open or stop
  that never finishes stays on **Scanning for cameras…**, **Opening the
  camera…** or **Stopping the camera…**; the desktop keeps drawing and closing
  the window or JukaLinux does not wait for it.
- A sound file in `data/jukalinux/sounds/` now plays as JukaLinux's startup sound; otherwise the JukaHub chime plays.
- The Terminal has no tty: full-screen programs do not work in it.
- JukaLinux's own words go through the translation layer like every other
  label: the interface language (Settings → General → Language) translates
  the Start menu, the window menus, setup and sign-in, Settings and the app
  titles. A word the catalogues do not hold shows in English: add the exact literal from `player/jukalinux*.go`
  as a key to `player/i18n/<code>.json`. A terminal's commands and their
  output are content and stay as written.
