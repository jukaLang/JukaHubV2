# Juka AI's device tools

Juka AI (Chat → **Juka AI**) is more than a chatbot: it can look at the
handheld to answer, and — when you say OK on screen — fix things. Ask "Why
won't my last game start?", "Free up space", "Play my vacation video" or
"Open that PDF" and Juka checks the device first instead of guessing. It can
open files the way Files does: videos in the video player, music in the music
player, images in the viewer, PDF/EPUB in the reader, and other files in Files.

Code: `player/aitools*.go` (the tools), `player/aiagent.go` (the loop),
`player/aiagent_view.go` (chips, the confirmation card, the voice orb).
Unverified on device as of 2026-11-17: built and checked statically only.

## What Juka can use

| Tool | What it does | Risk |
|---|---|---|
| `device_status` | Model, OS, JukaHub version, battery and charging, temperature, CPU clock and governor, power mode, memory, storage per card, Wi-Fi and Bluetooth radio | read |
| `read_logs` | JukaHub's own log, `errors.txt`, or the last game's RetroArch log; filter by text or subsystem | read |
| `network_check` | Online state, Wi-Fi signal (never the network's name), DNS, one HTTPS request, Bluetooth radio | read |
| `list_processes` | The processes using the most memory | read |
| `diagnose_game` | The "why won't it start?" checks from the game's options sheet: game file, emulator and core, BIOS, last launch's log. No arguments = the game launched last | read |
| `list_games` | Consoles and game counts, or games matching a title | read |
| `list_dir`, `find_files`, `disk_usage` | Folders, name search, identical copies (duplicate ROMs), what fills a folder | read |
| `read_text_file` | A text file (configs, logs, scripts); binary files and files with keys or passwords are refused | read |
| `open_file` | Opens a video, music file, image, PDF/EPUB or other file the way Files does, after you agree. Give a path or part of the file name | change |
| `search_settings`, `get_setting` | Settings rows, their values and choices | read |
| `retroarch_get` | RetroArch options, globally or in a core's override file | read |
| `performance_get` | Power mode, automatic CPU speed, CPU frequency set by hand and its choices, faster menus, faster game starts, CPU boost in games, heat limit, clock, temperature | read |
| `mail_inbox` | The newest messages of the mail accounts in Email & calendar, unread first: sender, subject, date, a 200-character snippet ([EMAIL_CALENDAR.md](EMAIL_CALENDAR.md)) | read |
| `calendar_agenda` | The synced calendars' events for the coming days (1-31): time, title, place, calendar | read |
| `open_screen` | Adds an "Open …" button under the answer (a Settings row or a screen) | read |
| `set_setting` | One Settings switch or choice, through the row itself | change |
| `performance_set` | Power mode, automatic CPU speed and/or the CPU frequency (`cpu_frequency`: `auto`, or a clock such as `1.4 GHz`; the nearest one the chip has) | change |
| `retroarch_set` | One RetroArch option, globally or for one core; a backup of `retroarch.cfg` is kept | change |
| `move_files`, `rename_file` | Move or rename on the same card | change |
| `delete_files` | Moves into the card's trash folder `.jukahub-trash/<time>/` (frees nothing until emptied) | change |
| `delete_files` with `permanent` | Deletes for good (also how the trash is emptied) | destructive |
| `stop_process` | Stops a process (system processes and JukaHub are refused) | destructive |
| `run_command` | One shell command, 20 s limit, output capped — **off** unless you turn it on | destructive |

## Asking first

- **read** tools run without asking. Each shows as a short line in the
  answer ("Checked storage · Read 40 log lines").
- **change** tools stop on a card in the chat: **A Allow**, **B Deny**,
  **Y Allow for this conversation** (Enter / Esc / Y on a keyboard, or click).
  "This conversation" ends at **New chat** (Y on the tab) or when the Juka AI
  history is cleared; a card still up then counts as no.
- **destructive** steps always ask, one at a time, even after Y; the card
  says it can't be undone and shows the exact command for `run_command`.
- A card nobody answers in 3 minutes counts as no. Juka is told what you
  decided; it never claims a change it did not make.
- Never changed by Juka: API keys, tokens, passwords, resets and erases, the
  three switches below, RetroArch's folders, paths, drivers and accounts.

Settings → **Voice & AI**:

- **Juka can use device tools** (on) — off makes Juka a plain chatbot again.
- **Let Juka change settings and files** (on) — off = Juka only looks.
- **Let Juka run terminal commands** (off) — for experts.

## Where files can be reached

The SD card (on a PC: your home folder), the Files root unless it is a whole
drive, the ROM folders and JukaHub's data folder. Never a system folder
(`/etc`, `/usr`, `/proc`, `C:\Windows`, …), and links are judged by where they
point. Moving or deleting is refused for a storage root, its top-level
folders (Roms, BIOS, Apps…), JukaHub's own program and data, any folder that
holds one of those, and key files (compared ignoring upper/lower case). Nothing
is moved into JukaHub's program or data folder. `run_command` takes one line
of at most 160 characters, so the card shows all of it.

## Privacy: what leaves the device

With an AI key, your question, the conversation so far and **the results of
the tools Juka used** go to that provider to write the answer — e.g.
file names and sizes, log lines, setting values. Before anything is sent,
results are scrubbed: stored keys and tokens (the AI keys, the RomM and
Discord tokens, saved passwords), `key=value` credentials, bearer tokens,
Wi-Fi `psk` lines, URL passwords and your home folder's account name. The
status and network checks leave out the Wi-Fi network's name and the device's
IP address; log lines and file lists can still name games, folders and
networks. Turn off **Juka can use device tools** to send only what you type.

## Offline: "lite" mode

The handheld's own model (Falcon-H1-Tiny 90M, 384-token context — see
[LOCAL_AI.md](LOCAL_AI.md)) is too small to call tools or read their results.
Without a key, or offline with a device question, Juka picks the read-only
tools by keywords (storage, Wi-Fi, battery, a game that won't start,
duplicates, errors, settings), runs them, and files what they found as the
answer. There is no "Offline — …" line in front of it: the answer's own words
are the whole bubble. Other questions offline wait for the connection as
before (or get one sentence from the offline model when there is no key).

With no key at all, **every** typed question is taken: no tool fits it, so
the installed offline model writes the answer (LOCAL_AI.md). Where neither is
available the reply names both ways to get one — install **Offline answers**
or add an AI key (Groq, OpenAI, Claude, Google Gemini, Qwen, OpenRouter,
DeepSeek, Mistral or Perchance, in Settings → General) — instead of refusing the question,
and the tab's "Add a … API key" banner stays. The three tool switches no longer decide whether
a typed question is accepted.

## Perchance (free, no API account)

Settings → General → AI provider → **Perchance** uses Perchance's free
[AI text generator](https://perchance.org/ai-text-generator). It has no API
keys: the page hands a browser-verified `userKey` to its own JavaScript, and
that key is what the "Perchance user key" field takes. On a computer:

1. Open perchance.org/ai-text-generator and press **F12**.
2. Open **Network**, then generate once on the page.
3. Open the `verifyUser` request and copy the `userKey` from its reply — or
   copy the whole reply: the field finds the key in it. A generate URL with
   `userKey=` works too.

The key expires: when Perchance says it needs a fresh one, repeat these steps.
Perchance answers text only. It cannot take Juka's device tools or look at
pictures; choose Groq, OpenAI, Claude or Google Gemini for those.

## How answers read

Juka AI starts with a short direct answer, then uses section labels ending
with `:` and `- ` bullet lines or `1. ` numbered steps when there is more to
say. The answer bubble draws each heading with an accent bar and accent text,
puts bullets and numbers in a small gutter (wrapped lines align under the
text), and shows code blocks in secondary ink. Light markdown a model adds
(`**bold**`, `#` headings, backticks, `[label](url)` links) is cleaned before
drawing. The prompt asks for exact JukaHub menu names, says what is uncertain,
keeps answers under about 150 words unless more detail is asked for, and tells
Juka to check the device with tools first when an answer depends on it.
Other people's messages stay plain text as typed.

## Using it without typing

- Chips above the composer: seven starters, then after each answer up to three
  follow-ups the model suggests, plus "Open …" when Juka points at a screen.
  Up from the composer reaches them; Left/Right; A asks.
- Offline, commands such as "open vacation.mp4" or "play my video" route
  to `open_file`; "open music" or "play videos" opens the player screen;
  "open files" opens Files. Each asks on the card before it opens anything.
- **R2** (keyboard **M**) on the Juka AI tab opens the keyboard already
  listening: speak, then Start sends.
- The voice orb sends device questions ("why won't my game start", "what's
  filling my card") through the same tools, **read-only**: nothing is changed
  from the orb. The in-game assistant stays read-only and has no tools.
- Other screens can ask through `aiAgentAskFromDeck(prompt)`, which opens
  Chat on Juka AI and sends the question.

## Stop, retry and ask again

- While Juka is writing, the round Send button becomes a **Stop** square.
  Press **A** on it (or click it), or press **B** / **Esc** on the Juka AI
  tab, to cancel the reply. A plain or vision answer keeps the words that
  already arrived; a stopped agent run leaves the question marked
  "Stopped — Retry asks again".
- A failed or stopped question offers **Retry** in its action bar.
- Any Juka AI answer offers **Ask again** in its action bar: the answer is
  dropped and its question is queued again.
- Agent replies stream their final answer into the typing bubble too; tool
  calls arrive as streamed deltas and run only once they are whole.

## Provider, model and connection test

- **Settings → General → AI provider** is one menu listing every provider
  (Groq, OpenAI, Claude, Google Gemini, Qwen, OpenRouter, DeepSeek, Mistral,
  Perchance); A opens the list. Each provider keeps its own key and model.
- **AI model** (right under the key) lists the models that provider offers,
  and stores the choice under that provider.
- **Test AI connection** sends one tiny message through the chosen provider,
  key and model chain and reports the result in a toast. The key sheet's
  **Test connection** does the same beside the key it checks.

## Instructions presets

Settings → **Voice & AI** → **Juka instructions** picks the extra
instructions Juka adds to its system prompt. **Default**, **Games**,
**Coding** and **Translation** are built in; **Edit instructions** changes the
active preset's text, **Add instructions preset** saves a new named one for
another job, and **Delete preset** removes a custom one. Presets are stored
in `jukauser.json` under `ai_prompt_presets`, so the active choice survives a
restart.

## Chat size and cost

The Juka AI tab's status chip shows the conversation's approximate size and
estimated cost for the answering provider/model (for example
`~1.2k tokens · ~$0.0004`; four characters to a token, published list prices,
not a bill). Once the conversation passes about 2000 tokens — where older
turns start being compacted — a banner warns that the chat is long and offers
a one-press **New chat** button.
