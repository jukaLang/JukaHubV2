# Voice command

Say what to open, and JukaHub opens it: a screen, an app, a game, a settings
page or a song. It also does the small things you would otherwise dig for:
the volume, the brightness, a screenshot, Wi-Fi and Bluetooth, the music. And
ask it anything else: a question that names nothing on the handheld goes to
Juka, JukaHub's assistant. Juka can also answer out loud, learn words of your
own and, while you play, help with the game in front of you.

## Opening it

| Where | How |
|-------|-----|
| Anywhere, on the handheld | **Menu** (the TrimUI button) opens the voice orb |
| Anywhere, on a keyboard | **F4** opens the voice orb (on the Voice command page, F4 starts or stops listening) |
| Start menu | **Tools → Voice command**, the full page |
| Home search | **Y** in the search sheet (**X** still edits the search) |
| Your phone | the **Voice** card on the phone companion page, or **Y** on the voice page for its QR code |

## The voice orb

Press **Menu** — or **F4** on a keyboard — and a glowing orb rises in the
bottom-right corner of whatever screen is up and says **Listening…**. It
wears the Juka AI look picked in Settings → General → **Juka AI icon** (the
new lit sparkle disc by default, or the original glowing sphere), and its
lights follow your voice. Say a command or a question:

* it stops listening by itself about 0.6 seconds after you stop talking, or
  sooner when the offline recognizer hears the end of the sentence (at most
  8 seconds), or press **Menu** again to send at once;
* **hold** Menu (or F4) and it listens for as long as you hold it (up to 8
  seconds) — let go to send, like a walkie-talkie. On a handheld this is
  only with **Hold Menu: screenshot** off (Settings → Controls): while it is
  on, as it is by default, holding Menu saves a screenshot instead (F4 on a
  keyboard still listens while held);
* **B** (Esc) cancels at any point, before or after it understood you.

Menu is read the way the TrimUI's own launchers read it: a tap acts when the
button comes up, a hold takes a screenshot (or opens the orb to talk), and a press
that another button joins is a chord, not a voice press — so **Menu + volume**
never opens the orb, and **Menu + Start** still
quits like **Select + Start**. A Bluetooth pad's PS or Xbox button is the
same Menu button on the handheld.

Then the orb says what it did, in a glass bubble beside it: "Volume 50%",
"Wi-Fi off", "It is 6:15 PM". A command that opens something says so
("Opening YouTube") and waits a moment, with a ring around the orb counting
down, so **B** can still stop a misheard one (**A** opens it at once). When a
name could mean several things the bubble lists up to four; the D-pad and
**A** pick one. When a request matches nothing, Juka answers it with Groq if a
key and connection are available, or with the optional on-device model from
**Settings → Voice & AI → Offline answers**. Groq is preferred because it is
faster and more capable; if it fails, the installed offline model takes over.
The local answer is labelled **Offline answer**. An unknown action cannot run
through the model; the bubble explicitly says **Command wasn't run**.

While Juka thinks without a Groq key, the bubble shows "Speed up by providing a
Groq key" with **Add Groq key** and, under it, **Type instead**: the D-pad
moves between the two and **A** (Enter, or a click) runs the one with the
focus. **Type instead** drops the wait and opens the keyboard ("Ask Juka");
what you type runs exactly as if you had said it, and the orb comes back with
the result. An answer whose fix is a Groq key ("add a Groq key") offers the
same pair. The orb and its text are a size up from the other panels' (Heading
for what Juka says, Body under it, Label for the controls) so the bubble reads
at arm's length.

An answer lingers for as long as it takes to read and does not hold the
controls: any button puts it away and does its own job, **Menu** asks again.
Music and a playing video pause while the orb listens (the speaker sits next
to the microphone; a video in a Watch Party keeps playing for the room) and
play on as soon as the clip ends, before the command runs, so "pause" and
"next song" act on the music that was playing.

With the on-screen keyboard up, **Menu** (or F4) is voice typing into the
field instead (not in the browser's address bar, which has its own keyboard),
and on the Voice command page it is that page's own microphone. Over a modal panel, the first-run tour, the arcade, JukaLand or a
running game, Menu keeps its old job (Back). **Settings → Controls → Menu
button: voice** gives Menu back to Back for good; on a keyboard F4 stays the
voice key.

On the page, **A** listens, **X** types a command instead, **Y** shows the
phone QR code and **B** goes back. While it listens, **A** stops early and
**B** cancels.

## Juka's voice

Juka reads voice assistant replies aloud, including the time, volume changes,
warnings and "which one?" prompts. It confirms actions such as opening a
screen after they run, so the orb closing does not cut off the reply. A command
sent from your phone is answered on the phone. The bubble stays up while Juka
talks; any button, **B**, or **Menu** to ask again stops the voice at once.

**Settings → Voice & AI → Juka's voice** is *Voice assistant* by default;
*Voice assistant and Chat* also reads a reply that arrives in Chat's **Juka
AI** tab while you are looking at it (leaving the tab stops it); *Off* keeps
every answer on screen. **Voice** picks one of Groq's six voices (Hannah,
Autumn, Diana, Austin, Daniel, Troy) or, where the device has one, its own.
**Hear Juka** says a short line in the chosen voice — or, when it can't, why.

Groq's voice is free but small: about a hundred answers and a few minutes of
speech a day. Only the first 600 characters of an answer are spoken ("The rest
is on the screen."), in sentence-sized pieces so the first plays while the
next is fetched; when the day's allowance is used up, Juka says so once and
rests. The first time, Groq may ask the account's owner to accept the voice
model's terms: Juka says so once and **Turn on Groq's voice** appears under
Hear Juka — on a PC it opens Groq's page in your browser, on the handheld it
shows a QR code for your phone. Accept, then press **Hear Juka**.

When Groq's voice can't speak (no key, no internet, the allowance, the terms),
a PC speaks with Windows' own voice, offline. On a TrimUI, JukaHub downloads
Piper's Lessac voice by itself once the startup tools (ffmpeg) are in place,
or right away from **Download offline voice** in **Settings → Voice & AI**
(that row also selects **This device** as Juka's voice). It reads text
without Wi-Fi, a Groq key or a daily speech limit. The download is about 90 MB
and uses about 105 MB on the card. **Hear Juka** checks that it can speak.
With no Groq key and no voice chosen, the offline voice is Juka's voice by
default. Groq is the faster choice when you have a key; **Speech recognition →
Automatic** tries it first and uses offline recognition when it cannot. A key
is optional. The orb mentions this once per launch while it is understanding
an offline recording. Lessac is Piper's "low" quality voice: it speaks at
16 kHz, which is about a quarter less work per second of speech than the
22 kHz Kristin voice JukaHub used before, so on the handheld's A53 cores Piper
keeps ahead of what it says instead of falling behind. A handheld that already
has Kristin keeps speaking with her and swaps to Lessac by itself the next
time it is online (about 60 MB; Kristin is removed once Lessac has said a
word). Lessac's checksum and size come from the Git LFS pointer of a pinned
piper-voices commit; if that pointer cannot be read on a first install,
Kristin is installed instead. The first piece Juka says is short — about six
words, cut at a comma when there is one, while a first sentence of up to
about ten words stays whole — and the pieces after it grow, so the first word
comes quickly and the voice does not stop to catch up. The log says how long
the first sound took (`Piper: first sound after …`).
With a key, Piper takes over whenever Groq cannot speak. Piper and the voice
model are checksum verified and resume after a dropped connection; the
voice's small settings file is checked for the shape Piper reads. Long
answers start playing after the first sentence while the rest is made.
To keep the first word quick, the voice loads while you are still talking (the
orb, the game assistant, or **Hey Juka**) and stays loaded until about ten
seconds after the conversation ends, then gives its memory back. Short
everyday lines ("Going Home", "Taking a screenshot", the launch greeting) are
kept as small sound files in JukaHub's data folder (`voice-cache/`, at most
about 12 MB) the first time a voice says them and play from there afterwards,
with no wait and almost no battery; the commonest ones are made in the
background while the voice is still loaded. Piper's sound goes through memory,
never the card, and on the handheld it runs on three of the four cores so
menus and the wake word keep one to themselves.
With **Your name** set, the shutdown's "Goodbye, *name*" ("See you soon,
*name*" for a restart) is said aloud as well, and the launch greeting ("Good
morning, *name*", "Good afternoon, *name*", "Good evening, *name*") plays at
once instead of being made at boot: the device's own voice makes all five lines
a couple of seconds after the name changes (once the keyboard is closed and a
game or Juka has finished), keeps them in `voice-name/` in the data folder and
puts the greetings into the cache above under the launch's own key (put back
from there if the cache drops them). The exit plays its line from memory
instead of loading Piper on the way out. A line is never played for another
name, nothing is made or said while Juka's voice is Off, the greetings are made
only where the launch speaks them (with Offline answers installed), and
clearing the name deletes them all (`byevoice.go`).
The voice files live in `Apps/JukaHub/required/juka-piper/`.
The [Piper engine](https://github.com/rhasspy/piper) is MIT licensed; the
[Lessac voice card](https://huggingface.co/rhasspy/piper-voices/blob/main/en/en_US/lessac/low/MODEL_CARD)
describes its training data and its licence (JukaHub does not ship the voice:
the handheld downloads it from Hugging Face), and the
[Kristin voice card](https://huggingface.co/rhasspy/piper-voices/blob/main/en/en_US/kristin/medium/MODEL_CARD)
identifies public-domain LibriVox recordings as its training data.

**No second, "natural" offline voice.** A Phonon 31M voice was tried
(2026-11-16) and removed again on 2026-11-17: on the TrimUI the voice has to be
as quick and light as possible, and Piper's 16 kHz Lessac is its lightest
English voice. A handheld that downloaded it deletes its folder
(`Apps/JukaHub/required/juka-voice/`, about 70 MB) at the next start.

Other Linux devices may also use espeak-ng, espeak, flite, pico2wave or Piper
(with a voice) in JukaHub's `required/` folder or on its PATH. Music and a
video play softer while Juka talks. Quiet Mode, a ringing alarm and starting a
game, a video or music silence the voice; the Interface sounds switch does
not, and the system volume sets how loud it is. The voice model has been
checked with Piper on a PC, but still needs its first Smart Pro playback test.

The Smart Pro downloads a local recognizer (once, after ffmpeg) for microphone
commands and voice typing when Groq cannot transcribe. An optional on-device model can answer
unmatched Menu requests without Groq after the **Offline answers** download;
see [Offline AI](LOCAL_AI.md). Describing a picture still uses Groq. Piper is
the separate offline voice that speaks the answer.

## Three ways to say it

**The handheld's microphone.** Press **A** (or **Menu** for the orb) and
speak. The first 0.3 seconds after the start chime are ignored, so the chime
itself never counts as speech. Listening stops by itself shortly after
you stop talking (at most 8 seconds); the chosen recognizer turns the clip into
words and the command runs. In Automatic mode on a Smart Pro, the bundled local
model takes over when Groq is unavailable, including with no key or Wi-Fi. With
Groq, the clip and a short list of names on this handheld (screen, app and
game titles) are sent to its service so that "JukaLand" or a game's title
comes back spelled right. With the local model both stay on the handheld.
Nothing is recorded until you ask, the
microphone closes as soon as the clip ends or the page is left (or something
else covers it — the Start menu, Quick Settings, a panel), and neither the
audio nor the words are saved or logged.

Just after the handheld wakes from sleep — its firmware turns Wi-Fi off while
it sleeps — the orb and voice typing work while Wi-Fi reconnects: the clip
waits up to 15 seconds for the network, and the bubble or the keyboard's strip
says **Reconnecting to Wi-Fi…** meanwhile.

**Finding the microphone.** The TrimUI Smart Pro has a built-in mono
microphone, but SDL's default capture device — ALSA's "default" PCM, which a
firmware may set up for playback only — would not open on it ("No microphone
found").
The orb, this page and voice typing now share one way in (`voicemic.go`),
which tries in turn: SDL's default device (what a PC uses), every capture
device the kernel lists in `/proc/asound/pcm` through ALSA's plug layer
(`plughw:0,0`, which converts the codec's own rate and channels), every
capture device SDL lists, and finally `arecord` on the same devices. A device
that opens but stays silent for 1.2 seconds is swapped for the next one, and
the one that gave sound is tried first the next time (on a PC only a device
that fails or gives no data at all is passed over: silence there is a muted
microphone, and the next device could be a webcam). The Smart Pro's and the
Brick's codec ships with its microphone inputs switched off, so before the
first recording JukaHub switches on the capture-side microphone switches
("ADCL Input MIC1 Boost Switch", "ADCR Input MIC2 Boost Switch" — never a
playback path) and lifts a microphone or ADC level whose bottom is mute when it
sits there; all of it is put back when JukaHub quits. If the orb still says **No microphone
found** or **The microphone gives no sound**, the log (category `mic`) lists
what was tried and why each one failed — the line a bug report needs — and the
phone (below) works without the handheld's microphone.

**Your phone.** The companion's `/voice` page (scan the QR code with the phone
on the same Wi-Fi) is one text field. Tap it, tap the microphone on the phone's
keyboard (Gboard, the iPhone keyboard, Samsung's) and speak: the keyboard turns
the speech into words on the phone, so no Groq key is needed and it works even
when the handheld's microphone does not. The handheld runs the command at once
and the phone shows the answer, or a list to pick from. A page on a plain-HTTP
address cannot use the phone's microphone itself (browsers only allow that on
HTTPS), which is why the keyboard does the listening. While a game or an app
has the screen, the handheld answers "busy — nothing ran", and that command
is dropped: it never fires later. A command the handheld has already started
(a slow Wi-Fi switch, say) is waited for a little longer; if there is still no
answer, the phone says it may have run. **Try again** resends the very same
request, which the handheld never runs twice — it answers from memory
instead.

**Typing.** **X** opens the keyboard; the same commands work typed, so the
page doubles as a command line.

## What you can say

| Say | It does |
|-----|---------|
| "open YouTube", "launch RetroArch", "go to the browser", "show me the trophies" | opens the screen, app or game with that name |
| "play Mario Kart", "play Kirby's Dream Land" | starts the game (or plays the song) |
| "YouTube" | a name on its own opens it too |
| "Bluetooth settings", "open the display settings" | the settings row rather than the screen |
| "volume 50", "set the volume to seventy percent", "louder", "turn it down", "mute", "volume off", "unmute" | the system volume ("unmute" returns to the last audible level) |
| "brightness 70", "brighter", "dim the screen" | the screen brightness |
| "take a screenshot" | captures the screen you came from |
| "turn off Wi-Fi", "Bluetooth on", "turn on airplane mode" | Quick Settings' own switches; switching a radio **off** (or airplane mode on) waits the same cancellable moment as opening something, because afterwards voice has no internet to switch it back |
| "pause", "resume", "next song", "previous song", "play some music" | the music player |
| "go home", "open the home screen", "go back", "quick settings", "turn off the screen" | moves around |
| "close all apps", "close everything", "free up memory" | closes every game and app JukaHub started (and, on the handheld, ones a crash left running) and says how much memory came back; Juka's offline AI stays. Over a game, through the game assistant, it closes background apps only and keeps the game |
| "search the web for cat videos", "google pancakes" | the Browser, with your search engine |
| "search for mario", "find my notes" | the Home search sheet, with the words typed in |
| "what time is it", "what's the date", "how much battery is left" | answers on the page |
| "quit JukaHub" | the usual quit confirmation; on a setup without the Exit screen, a one-row list whose press is the confirmation |
| "open the emulators", "RetroArch menu", "open PPSSPP", "GBA emulator", "Dolphin" | the Emulators page, or the emulator itself started without a game, on its own menu (RetroArch, a PC emulator, JukaHub's PPSSPP); other tiles open the Emulators page with that tile selected; nothing is installed by voice |
| "control profiles", "update emulators", "core builds", "BIOS doctor", "RetroAchievements" | those pages |
| "open voice shortcuts" | your own words (below) |

"Hey Juka", "please", "can you" and a trailing full stop are ignored; numbers
can be words ("seventy five"). "Hey Juka" on its own, and what speech
recognition writes for a breath or a near-silent clip ("you", "thank you",
"bye"), answer "Didn't catch a command" instead of opening something.
Commands are English for now.

## Changing settings by voice

Say what you want changed the way you would say it to a person: "turn on dark
mode", "turn off background music", "make the text bigger", "set the theme to
ocean", "set screen timeout to 5 minutes". Ask "is Wi-Fi on?" or "what is my
brightness?" to hear a setting. Any switch or list in Settings works, by its
name or a common one ("low power mode", "haptics", "Hey Juka"), offline too.
Pages, text fields, keys and resets are never pressed for you; voice opens them
instead. If a phrase isn't understood and you have a Groq key, Juka can still
make the change, and JukaHub checks it against Settings first. In a game, "turn
the volume down" or "make it brighter" works the same.

## Your own words

**Settings → Voice & AI → Voice shortcuts** teaches the voice assistant words
of your own (the Voice command page's **Shortcuts** button and "open voice
shortcuts" open the same page). **Teach a word**, then: say it — the way you
will say it later, so speech recognition spells it the same way next time — or
type it; pick what it opens — a screen, a setting, an app, a game, a file, an
emulator, **A voice command…** ("brightness 10", "turn off Wi-Fi": the page
shows what it will do) or **A web page…**; check it and **Save**. On the list,
**A** changes a word, **X** deletes it and **Y** tries it.

A taught word comes before the built-in commands — the page warns when a word
is also one ("home", "back") — except "cancel" and "help". It also works after
"open" or "play" and with "the" or "menu" around it, and a long phrase heard a
letter off still counts when no other word is that close. Up to 50 words of up
to 40 letters. A game or a file that has gone is said plainly ("“kart” was for
Mario Kart, which is not here any more") instead of opening something else.

## How it decides

A name is looked up in exactly what Home search finds — every screen and
settings row with the words people use for them, the Apps launcher, recently
played games and the ROM library, the indexed media and book folders and the
Continue timeline — with the same ranking. Three things change because the
words are spoken:

* a settings row loses to a screen with the same name unless you said
  "settings";
* "play" prefers games, music and what you were watching;
* a misheard name still gets somewhere: a title a letter or two off is
  offered in the list. It opens by itself only when it is at least 88% the
  same — in practice one letter off a title of nine letters or more — and no
  other title is close;
* a name of three letters or fewer opens by itself only on a whole title, a
  whole title word or an exact synonym ("tv" opens Live TV), never on the
  start of a longer word ("the" does not open Themes);
* JukaHub's own applets (JukaLand, the Browser, Trophies, PS Remote Play) are
  in the Apps list and are screens too; they count once.

A match opens on its own only when it is clearly the one meant; then the page
shows "Opening …" for a moment, so **B** can still stop a misheard command
(**A** goes at once). When a name could mean several things — two games
called "Super Mario …" — the page lists them. When nothing matches, it offers
**Search for it** (the Home search sheet with your words) and, online,
**Search the web**. **B** on the screen a command opened goes back to where you
were before you spoke, not to the voice page.

## Asking about the game you're playing

**Settings → Voice & AI → Game assistant** (on by default) lets Juka know
which game you play. JukaHub notes the library game it launches; while it
runs, and for half an hour after it ends, every question to Juka — in Chat,
with the voice orb, about a picture — is told "the player is playing *Title*
(*System*)", so "this game" means that game. Games JukaHub did not start are
not named, and only the title and the system go to Groq, with your question.

On a TrimUI, hold **Select + R2** for a moment in a game. The game pauses (as
it does under a ringing alarm), its last picture stays on screen, dimmed, with
the game's name in the corner, and the orb listens: "Ask about *Title*". Stop
talking and Juka answers in a wide bubble and out loud — **Read answers aloud
in games** (on by default) speaks it even when Juka's voice is off, and
turning it off leaves the text alone. With a Groq key and connection, Groq
answers first. When Groq is unavailable, **Offline answers** can give a short
hint from the game's title and your words; it cannot see the paused picture
offline. **A** (or R2) sends early or asks again; **B**, **Menu** or pressing
Select + R2 again (no hold needed this time) goes back to the game. Over a game
every sentence is a question — a command such as "open YouTube" is not run,
because it would leave the game paused
behind another screen. The game resumes by itself after three minutes, and an
alarm that rings meanwhile takes over.

**Juka can see the game screen** (off by default, shown once the assistant is
on) sends that paused picture with your question to Groq's vision model, so
Juka can read the level, the menu or the puzzle in front of you; if the screen
holds no picture JukaHub can read, the question goes as text. Nothing is
loaded while you play: the only thing running during a game is a small watcher
of the pad's buttons, and the screen, the microphone and the network are used
only when you hold the chord. On a PC the orb (**F4**) and Chat know the game
after you return to JukaHub; nothing is drawn over a game's own window. None
of this has run on a handheld yet.

## Asking about what's on screen

Ask the orb about whatever you're looking at: "What's this?", "Read this to
me", "What does it say?", "Which one should I pick?", "Explain this setting",
"Translate that". When the orb starts listening it takes one picture of
JukaHub's screen — without the orb on it — and, with a Groq key, sends it to
Groq's vision model together with your question. The picture is kept in
memory only and is gone once the answer is done; it is never saved. The
Phone Companion's pairing code is blanked out of it, and no picture is taken
while the pairing code is enlarged. Over a paused game the game assistant's
own picture is used instead.

Juka is also told which screen you're on and what is highlighted ("Settings,
Theme & look; highlighted: Glass"). Offline answers can't look at
pictures, so they only get that line.

Settings → Voice & AI → **Let Juka see the screen**:

- **Off** — no picture and no screen name.
- **When you ask about it** (default) — the picture goes when the question
  points at the screen: this, that, here, screen, highlighted, "looking at",
  "which one", "what does it say", "where am I"…
- **Every question** — the picture goes with every question to Groq.

If the vision model can't answer, Juka answers the question as text instead.

## Asking about the device

Questions about the handheld itself — "why won't my game start?", "what's
filling my card?", "is my Wi-Fi working?", "what's draining the battery?" —
go to Juka with its device tools, **read-only**: Juka looks at the game's
files and log, the storage, the network or the battery and says what it
found. Nothing is changed from the orb; to fix something, ask in Chat →
Juka AI, where every change waits for your OK. See [AI_TOOLS.md](AI_TOOLS.md).

## Hey Juka

On a Smart Pro with offline speech installed, **Settings → Voice & AI → Hey
Juka** (off until you turn it on) lets you call Juka without a button: say
"Hey Juka" on Home or any menu and the orb opens already listening. You can
say it all in one breath — "Hey Juka, open YouTube" — the words after the name
are kept. When you go straight on talking a short buzz replaces the start
chime, which would land on your words. In a game, **Hey Juka in games** (on
with it, needs **Game assistant**) opens the game assistant over the paused
game, just like holding Select + R2.

It listens on the handheld only: nothing is recorded, kept or sent. It stands
aside while anything else uses the microphone (the orb, voice typing, the Voice
command page, Chat's microphone), while Juka speaks, while a video or music
plays, while the keyboard is up, while Battery Saver is on, and while the screen is
off, dark or asleep.
When a Groq key and Wi-Fi are available, Groq still transcribes the command
first. The already loaded offline recognizer prepares a backup during a wake
handoff so a Groq failure does not need to load it after you finish speaking.

What it costs: the offline recognizer stays loaded while Hey Juka is on —
roughly 100–150 MB of the Smart Pro's 1 GB (the log line "offline speech
server ready" shows the real figure). In a quiet room it only measures the
sound level, well under 1% of one core. Once something is heard it decodes
with a tiny grammar ("hey" plus the name, everything else ignored) on one
core; a loud game keeps it decoding, which is what **Hey Juka
in games** turns off. It gives its memory back when free memory runs low.

## Voice unlock

The startup lock (Settings → Privacy & data) can take a spoken phrase beside
its button code or password: **Voice unlock** is **Code or voice** (the lock
screen listens for the phrase by itself for 90 seconds when offline speech is
installed; **R2**, or **V** on a keyboard, listens again; the code always
works) or **Code and voice** (the code, then the phrase). Never the phrase
alone. It is set after the current code by saying it twice (at least 8
letters, at most 8 words); both must be heard the same. Only a salted hash is
kept, with the recognizer that heard it: offline speech when installed (then
nothing leaves the handheld), else Groq, which listens only when R2 asks.
Five misses in a row rest the phrase until the right code. It recognizes
words, not voices: anyone who hears the phrase can say it.

## Pictures and videos

In Chat's **Juka AI** tab, attach a picture, a video or a recording (the
paperclip, or **X** in the composer) and ask about it — or send it alone and
Juka says what is in it. Pictures go to Groq's vision model at most 1024
pixels on their long side; a video is shown as three frames with the words of
its first ten minutes (Whisper, the service voice typing uses); a recording is
heard. Follow-up questions keep them until **New conversation**, the bubble
says **Watching the video…** while the handheld prepares one, and HEIC and
other formats JukaHub cannot open are refused when attached. Only what is sent
to Groq with your key leaves the device. Videos need ffmpeg, which installs
itself like the player's.

## Voice typing

Voice typing writes what you say into the on-screen keyboard's field. On Smart
Pro, **Settings → Voice & AI → Speech recognition** offers **Automatic** (the
default: Groq first, then offline if Groq fails), **Offline on device**, and
**Groq**. The offline option needs no API key or Wi-Fi after installation.
Press **R2** while the
keyboard is up — or the mic chip in its top row, **Menu** on a handheld,
**F4** on a keyboard — and press again to send; **B** cancels. R2 works in the
browser's address bar too, and with the pointer up over the page above the
keyboard L2 and R2 still scroll. **Settings → Voice & AI → Start voice typing
when the keyboard opens** makes a Chat message's keyboard listen as soon as it
opens, for people who text by voice; it stops on its own when nothing is said
for a few seconds, and password, key, address and search fields never listen.
Offline speech is not in the app download: once ffmpeg is installed, a Smart
Pro connected to Wi-Fi downloads and verifies the roughly 90 MB speech package
by itself (before the offline voice), and
**Settings → Voice & AI → Install offline speech** then shows **Ready**.
Press that row to start the download yourself at any time; with speech
recognition set to Groq only, nothing is downloaded until you do. A Smart Pro
that was installed from an older package keeps the copy that came with it.

Offline English is decoded while you speak: the recognizer loads when the orb
or the game assistant starts listening and turns each moment of audio into
words as it arrives, and the orb shows them as you talk. When you stop, the
answer is ready almost at once instead of after a fresh start of the
recognizer (about six seconds for a short question before). It also hears
the end of a sentence itself, so the orb can stop listening a little sooner.
It stays loaded for about 15 seconds after use for a follow-up, and lets go at
once when a game starts or memory runs low. A speech package from before this
change is replaced once, in the background, by one that can do it; until
then, and for other languages, the clip is recognized after it ends as before.

Voice typing never needs a Groq key: with no key the bundled recognizer does
the work, and the strip says **"Typed offline — a Groq key makes voice typing
faster"** once per keyboard after the words are in the field (the strip's pill
opens the key sheet; the focus stays where you were typing). With neither the
key nor offline speech, the strip says so and names Settings → Voice & AI,
where both are set up.

While recording a Chat message, provisional words appear in the keyboard field
and the Chat composer as you speak. Both recognizers work on clips rather than a
continuous stream, so the text updates in short bursts and may correct earlier
words. Stopping the recording gets one full transcript and puts it in the draft;
**B** discards the preview and keeps the draft as it was. In Automatic or Groq
mode with a working connection, live preview sends interim clips to Groq while
the microphone is open, including when you later cancel. In Offline mode,
preview runs locally with the faster English recognizer; it may still update more slowly,
depending on the device's workload. Local audio and text travel through memory
and process pipes without being saved to a file.

## Files

* `player/voiceorb.go` — the orb: the Menu button and F4, listening and
  push-to-talk, the bubble, the choices, Juka's answers, the drawing.
* `player/voicemic.go` — the microphone the orb, the page and voice typing
  share: the devices it tries, the silence check, the codec's microphone
  switches, the channel a mono microphone lands on.
* `player/voicecmd.go` — the page: listening, the Whisper request, the
  confirm pause, the choices, the phone QR sheet.
* `player/voicecmd_intent.go` — the parser: what a sentence asks for (pure).
* `player/voicecmd_resolve.go` — which target a name means (pure ranking).
* `player/voicecmd_exec.go` — what each command does, through the existing
  controls.
* `player/voicecmd_phone.go` — the phone page and `/api/voice`.
* `player/tts_*.go` — Juka's voice: the answer made speakable, the Groq
  request, WAV decoding, playback and the duck, the device's own voice, the
  Settings rows.
* `player/voiceshortcuts.go`, `player/voiceshortcuts_ui.go` — taught words:
  storage, matching, what each does; the Voice shortcuts page.
* `player/voiceemu.go` — the emulators and their pages as voice targets.
* `player/gameassist.go`, `player/gameassist_linux.go` — the game assistant:
  what Juka knows, the Select + R2 watcher, the overlay over a paused game.
* `player/groqvision.go`, `player/vision_chat.go`, `player/vision_video.go` —
  pictures and videos for Juka.
* `player/vkvoice_button.go` — R2 on the keyboard, and voice typing that
  starts by itself.
* `player/voiceai_settings.go` — Settings → Voice & AI.
* `player/stt_stream.go`, `player/native/vosk-cli.c` — offline speech decoded
  while it is spoken: the warm recognizer and its pipe protocol.
* `player/wakeword.go` — "Hey Juka": the sound gate, the phrase, the hand-over
  to the orb and the game assistant, its Settings rows.

## Not yet

* Languages other than English (the parser's phrases are English; Whisper is
  asked for English).
* Offline recognition on Windows and other TrimUI models; the first bundled
  model targets the Smart Pro.
* Juka's voice in languages other than English (Groq's Orpheus and the
  downloadable Lessac voice are English).
* "Hey Juka" on Windows or other handhelds (it runs on the Smart Pro's
  offline recognizer), and a name the small model does not know: it listens
  for the spellings it does know ("juka", "yuka", "joker", …; the log says which).
* Proof on the hardware: the microphone fallbacks and the codec switches come
  from the Allwinner driver's control names, not from a Smart Pro on a desk;
  the first report from a handheld will say which device answered.
