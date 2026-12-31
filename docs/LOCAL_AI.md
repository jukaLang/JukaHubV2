# Offline AI on the TrimUI Smart Pro

The original Smart Pro can hear voice commands without a Groq key. Its four
Cortex-A53 CPU cores run a compact Vosk recognizer for English. A
multilingual Whisper model handles other languages and a Vosk startup failure:
Whisper tiny with 8-bit weights (about 44 MB instead of 78, made by the build
from the pinned model) — the smallest Whisper model, at 8 bits rather than 4
or 5 because the A53 has no fast way to unpack those and tiny loses words
below 8. A package from before it is replaced once, by itself,
when a newer release is out. Both come in a roughly 90 MB package that
JukaHub downloads by itself after
ffmpeg (it is not part of the app download; see [VOICE.md](VOICE.md)).
**Settings → Voice & AI → Speech recognition → Automatic** uses Groq when a
key and connection are available, then falls back to the local recognizer.
**Offline on device** keeps recognition local all the time. The earlier
one-shot Vosk path recognized a three-second English question in about six
seconds because it loaded the model after recording. The warm Vosk
server now decodes while you speak and keeps the model loaded between turns;
Whisper remains a slower fallback (about 30 seconds on that same clip).
Provisional Chat words and final voice typing use the fast English path. The
app logs recognition time without logging speech.

The original Smart Pro's PowerVR GE8300 graphics chip has no usable OpenCL or
Vulkan compute runtime on the supported firmware. Speech and the optional
text model therefore run on the CPU. The model loads while you are still
speaking and stays loaded for about 30 seconds after the last answer. It is
unloaded when a game starts, or sooner if other apps need the memory.

## Install offline answers

In **Settings → Voice & AI**, press **Offline answers**. JukaHub downloads and
verifies an optional roughly 70 MB package on the SD card, then shows
**Ready**. The first installation needs Wi-Fi and sufficient card space; after
that, answers work without Wi-Fi or a Groq key. The download can resume after
a dropped connection. Groq remains the first choice when a key and connection
are available; the installed model answers if Groq fails or is unavailable.

Press **Menu** and ask something that is not a device command, such as “What
is a comet?” Known commands still use JukaHub's normal command parser. If an
unknown action is spoken, the bubble says that the command was not run and
offers an answer or suggestion. The model cannot open apps or change settings.
Offline answers appear word by word in the bubble and are spoken with Juka's
selected voice. A paused game's assistant can give text hints from its game
title offline; it cannot see the screen without Groq. **Download offline
voice** installs the separate Piper voice when spoken playback is needed
without Groq. The voice also loads while you speak
and stays loaded between lines, so Juka starts talking as soon as the first
sentence exists. Short command replies, such as "Opening YouTube", use it
too.

When offline answers and an offline voice are installed, Juka also speaks the
time-of-day greeting on launch, followed by **Your name** if one is set in
Settings → General. It waits for the startup chime and follows the **Juka's
voice** and Quiet Mode settings.
If the offline voice is missing but Groq's voice is available, Juka uses that
for the greeting.

## How it stays fast

On a Smart Pro without Groq, pressing **Menu** starts three things while
you talk:

- the CPU runs at full speed for the question, the answer and the spoken
  line, then returns to its usual setting. It returns at once when a game
  starts. If the hub stops unexpectedly, the next start restores the
  original CPU setting. The boost uses the game launch CPU setting; when
  launch profiles are off in settings, there is no boost.
- the offline model loads in the background (`llama-server`, reachable only
  from the handheld itself on a random port with a random key). It reads
  Juka's fixed instructions once, so each question only adds its own words.
  Words appear in the bubble as they are written, and generation stops at
  the first full sentence.
- the Piper voice loads, if Juka will speak with it.

Memory comes first on a 1 GB handheld. Speech recognition keeps about
150 MB free while you talk. The smaller model preloads with about 310 MB
available; otherwise it loads after your words are recognized, if about
190 MB is available. Piper preloads with about 120 MB more. If memory is
needed elsewhere, the idle model and voice close. If the system runs out of
memory, it stops the model before JukaHub.

When there is not enough, JukaHub makes room before it gives up. It clears
its own picture caches and hands free memory back to the system, stops idle
helpers the answer does not need (a loaded voice, the idle speech
recognizer, web-video link lookups, the media library scan), drops the
system's file cache and, only while no game or app is on screen, closes apps
left running in the background, such as an emulator a crashed JukaHub left
behind; a message names them. The speech recognizers make room the same
way when you speak to Juka; loading one for "Hey Juka" or ahead of time
only takes the light steps (caches, idle helpers, at most once a minute),
never closes an app and never runs behind a game. Only when that is still
not enough does Juka say there is not enough memory and offer **A: close
apps and ask again**. The log's `mem` lines say
what was freed, for example `freed 64 MB (caches, Go heap, Piper voice, page
cache) for offline AI`. While nothing is playing and less than 200 MB stays
free, JukaHub also runs the light part of this by itself every few minutes;
that never closes an app.

A recent light automatic trim does not delay the full cache clear needed for
an offline AI question.
When you leave Chat, JukaHub also releases older processed pictures and video
frames, keeping the newest one for a follow-up.
Leaving Browser also frees its open page, images and back/forward page cache
after the screen closes. Browser refetches the last address when reopened;
bookmarks, cookies and saved site data remain.
Leaving Media and the Ports or Homebrew stores releases their thumbnail or
screenshot memory after the screen closes. Those pictures reload when needed.
Leaving Chat releases its decoded pictures, avatars and message layouts too;
an open picture stays visible until its viewer closes.

On a handheld with 1.5 GB of RAM or less, **Settings → Performance →
Extra memory (swap)** (on by default) adds a safety net a couple of minutes
after start: compressed memory in RAM (zram) when the kernel has it, then a
`jukahub.swap` file on the card below it: 256 MB, or 3.8 GB when a 1 GB
handheld can spare it or the card has more than 16 GB free. The file is made
only with its size plus 1 GB free on the card and is kept a last resort
(swappiness 10), so the card is written only under real memory pressure. An
older, smaller file is replaced when the card can hold the larger one. Some
FAT32 or exFAT cards cannot hold a swap file on the stock kernel: the log
says so once and JukaHub does not try again until the switch is turned off
and on. Any other swap that is already on is left alone. The memory
check counts part of the free swap: no more than idle programs could move
out, a third of that for zram and half for a file, and never more than half
of what the model needs. The memory figures on Home and in the Hardware
screen still show RAM only.

The package contains
[Falcon-H1-Tiny-90M-Instruct Q4_K_S](https://huggingface.co/tiiuae/Falcon-H1-Tiny-90M-Instruct-GGUF),
a 57,361,024-byte quantized GGUF model with hybrid Mamba and attention layers,
and a CPU-only [llama.cpp](https://github.com/ggml-org/llama.cpp) runner built
against an old enough Linux C library for the handheld. The model's
Falcon-LLM License (based on Apache 2.0, with an acceptable-use policy) is in
the package as `MODEL_LICENSE.txt`. The source, model and both licenses are
pinned by revision and SHA-256 in `player/native/build-llm.sh` (the model
license text is kept beside it); the release package has a checksum for every
file. The installer checks the release asset, the package checksums, and
whether both runners start on the device. The prompt uses the same
ChatML-style roles as the earlier model. Inference uses a 384-token context,
three threads, and up to 32 new tokens. The model stays in memory while
loaded. A game on screen is never closed to make room: close it yourself if
the memory check still asks for space.

Earlier 135M and 360M packages are no longer used. With one installed,
**Offline answers** shows **Install**; installing the Falcon package replaces
the old model files. Packages without `llama-server` load the model for each
answer, which is slower. After an offline answer on Wi-Fi, JukaHub checks once
for a newer build. You can also update it from **Offline answers** (**Update**)
in Settings. The current package keeps working until the new one has been
verified. The small model is slower and less capable than Groq, and current
facts may be unknown to it. Pictures, video, and Chat's Juka AI tab still use
Groq.

The optional model package is `JukaHub-OfflineAI-linux-arm64.zip` on JukaHub
releases. It is built by `.github/workflows/offline-ai.yml` on its own runner,
so the app archives never wait for it; a release that goes out without it
makes JukaHub install the model from the newest release that has one.
JukaHub stores an installed copy in its data folder as `juka-llm/`.
Once installed, it can be used entirely offline.

Offline, Chat's Juka AI tab can still check the device: without a Groq key,
or without internet for a question about storage, a game that won't start,
Wi-Fi, battery or settings, Juka runs its read-only tools and files what they
found as the answer, with no "Offline — …" banner in front of it. The model
above is too small to call tools itself; see [AI_TOOLS.md](AI_TOOLS.md).

The model is asked with JukaHub's own context in front of it, so its one
sentence is about this handheld rather than a general answer: it is told it is
Juka on a TrimUI Smart Pro, that JukaHub starts ROMs through RetroArch cores
(PS2 with ARMSX2, GameCube and Wii with Dolphin, plus PSP, N64, DS, Dreamcast
and older consoles), that the Games screen is where they start and that
Settings holds Display, Controls, Wi-Fi, Games & emulators and Voice & AI.
The context is a single short paragraph because the model's whole context is
384 tokens shared with the question and the answer (`offlineAIContext` in
`player/offline_ai.go`).

Typing works without a key whether or not device tools are on: a question no
tool answers goes to this model. When the model is not installed the reply says to install it in
**Settings → Voice & AI → Offline answers** (or add a Groq key), and the tab
keeps its "Add a … API key" banner. Pictures and files still need a key whose
provider can see (Groq, OpenAI, Claude, Gemini, Qwen, OpenRouter or Mistral;
their vision models read them).
