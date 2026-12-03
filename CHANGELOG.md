# Changelog

Notable changes to JukaHub. The format is
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow the
`Version` field in [`player/jukaconfig.json`](player/jukaconfig.json), which is
what the About screen and the updater read.

[GitHub releases](https://github.com/jukaLang/JukaHubV2/releases) are the record.

## [Unreleased]

### Added

- **Live TV has a custom playlist URL input, so a playlist can be added by URL, not only by dropping an .m3u into the tv folder.** Juka, 2026-12-03: the Live TV scene's new **Custom playlist URL (optional)** input (variable `iptv_url`) sits above the channel list, mirroring the Podcasts scene's custom feed URL input. Pressing **Load Playlist** with a URL entered loads that playlist - fetched and parsed as m3u - without a URL it still refreshes the local tv/ playlists or the public iptv-org list (cached for six hours). `player/jukaconfig.json` carries the input; `docs/CONTROLS.md` and `player/helpdocs/CONTROLS.md` describe it, and `player/tvplaylist_config_test.go` pins the LiveTV layout in both shipped configs.
- **AndroidRT's Java startup now prints to the log, parses and formats numbers the way Java does, searches and compares text, sorts, fills and copies arrays, and answers `Character`'s ASCII classes - and a bad number, a bad index or a null receiver is a catchable exception with the right class instead of a crash.** Juka, 2026-12-03: "keep improving AndroidRT. We want to be able to run as many of the android apps as possible...so please keep adding support for java based apps too". `player/androidrt/src/jnibase.c` adds this tier to the objects and method tables the runtime already had, so real DX/D8-compiled `invoke-*` resolves. `java.lang.System.out`/`err` are real `java.io.PrintStream` objects with `print`/`println` for String/Object/int/long/boolean/char/float/double/`char[]`/no argument and `flush`, each writing one line through the same `__android_log_write` the framework's own log uses (tagged `System.out`/`System.err`), so an app's own diagnostic lands in the game log instead of being a no-op. `Integer.parseInt` follows Java exactly - the radix is honoured, surrounding whitespace is refused (`Integer.parseInt(" 12 ")` throws, although C's `strtoll` would have accepted it), an overflow is a `NumberFormatException` - with `toBinaryString`/`toOctalString` beside `toHexString`; `Long.parseLong`/`(String,int)` and `toHexString`/`toBinaryString`/`toOctalString`; `Double.parseDouble`/`Float.parseFloat` trimming and accepting the trailing `f`/`d` Java allows while refusing C's hexadecimal float syntax; `Double.toString(D)`/`Float.toString(F)`; `Boolean.parseBoolean`. `java.lang.Character` answers its ASCII cases (`isDigit`/`isLetter`/`isLetterOrDigit`/`isAlphabetic`/`isWhitespace`/`isSpaceChar`/`isUpperCase`/`isLowerCase`/`toUpperCase`/`toLowerCase`/`digit`/`getNumericValue`/`toString`). `java.lang.String` gains `equalsIgnoreCase`/`compareToIgnoreCase`/`repeat`/`indexOf(int)`/`indexOf(int,int)`/`lastIndexOf(int)`/`startsWith(String,int)`. `java.util.Arrays` gets `toString` for int/long/char/boolean/byte/short/float/double/`Object[]`, `fill` for the same kinds, `copyOf`/`copyOfRange`, `equals` (element-wise, `Object[]` through the runtime's `equals`) and a real `sort` - qsort for int/long/char/byte/short, Java's total order for float/double (NaN greatest, `-0.0` before `0.0`), and `Object[]` only when every element is a `String` (another element type is a catchable, logged-once `ClassCastException`, never a guessed order). A null receiver, a bad element index and an unparsable number are catchable `NullPointerException`/`ArrayIndexOutOfBoundsException`/`NumberFormatException` instead of aborting the launch. Proof is real DEX bytecode through the interpreter: `tests/smoke/mkdex.py` emits a `test/Startup.run()` method standing in for real Java startup code (its own class, its own frame) and a second `test/Trap.run2()` so the three refusals keep their own catch handler list, and `tests/smoke/dexvm_test.c` reads those values back, captures the two streams' log lines around the launch and checks them - 290 DEX checks, up from 289. The full host suite is **`== smoke: 638 passed, 0 failed, 1 skipped ==`** (616 plus 34 new assertions; the java-app fixture's bound-class count moves to 16/27 because the fixture gained a class). A defect the fixture found was fixed at the root: `Integer.toBinaryString`/`Long.toBinaryString` returned an unterminated buffer. No new compiler warnings and no debug output left behind; docs, `player/androidrt/README.md` and `docs/ANDROID.md` describe the surface. Not checked: no handheld was involved in this pass; this API surface is host-proven only.
- **AndroidRT runs the `System`, `StringBuilder`/`StringBuffer`, `String.format`, list/map and boxed-object calls a Java app makes on its first screen, so a startup that builds a string, formats a number, fills a list or looks a key back up works instead of answering null or throwing.** Juka, 2026-12-03: "keep improving AndroidRT. We want to be able to run as many of the android apps as possible...so please keep adding support for java based apps too". `player/androidrt/src/jnibase.c` adds the next tier on the objects and method tables the runtime already had, so real DX/D8-compiled `invoke-*` resolves. `java.lang.System`: `currentTimeMillis`/`nanoTime` from the host clock, `arraycopy` for object and primitive arrays with Java's rules (a type mismatch is an `ArrayStoreException`, a bad range an `ArrayIndexOutOfBoundsException`), `getenv(String)` reading the process environment (null when unset) and `getenv()` answering a real `HashMap` of it, plus `getProperty` and `identityHashCode`. `java.lang.StringBuilder` with `new StringBuilder()`/`(String)`/`(int)`, `append` for String/int/long/boolean/char/float/double/`Object`/`null` returning the receiver so `a.append(x).append(y).toString()` chains, `insert`/`deleteCharAt`/`substring`/`indexOf`/`setLength`/`reverse`/`length`/`charAt`/`toString`, and `java.lang.StringBuffer` as the same implementation behind its own return descriptors. `java.lang.String.format` for `%s %S %d %x %X %f %c %b %B %n %%` with `-`, `0`, `+`, space and `,` flags, width and precision, and the `(Locale, ...)` overload - an unsupported conversion or a bad argument is a catchable `java.util.UnknownFormatConversionException` (on the `IllegalFormatException` chain) logged once, never a wrong string; float and double text now uses Java's own shortest round-trip form (`3.0`, `1.0E10`) everywhere, boxed types included. `java.util.ArrayList`: `add(int, E)`, Java's `[a, b, c]` text and an iterator whose `remove` deletes exactly the element just returned; `java.util.HashMap` now keeps tombstones instead of re-placing entries on removal, so an iterator's `remove` leaves the other slots (and the iterator) valid, and its `toString`/`keySet`/`values`/`entrySet` print Java's `{a=1}`, `[a, b]` and `[a=1]` shapes; `equals`/`hashCode`/`toString` on `Integer`/`Long`/`Boolean`/`Float`/`Double` agree with Java (value equality, an `Integer` never equal to a `Long`, NaN equal to NaN and `0.0` distinct from `-0.0`), which is what makes `ArrayList.contains`, `HashMap.get` and a set lookup find what was put in. Proof is real DEX bytecode through the interpreter: `tests/smoke/mkdex.py` emits the calls DX/D8 emit (plus a `test/Trap.run()` method so the two refusals have their own catch handler list) and `tests/smoke/dexvm_test.c` reads back 34 new values - the two clocks, an `int[]` copied into the middle of another array and a `String[]` element for element, `getenv` by name and through the `Map`, a caught `ArrayStoreException` with the next instruction provably skipped, a chained `append` (`v=42true2.0`), `insert`/`deleteCharAt`/`substring`/`indexOf`, a reversed `StringBuffer`, `String.format` (`s-42-true-A`, `00042|ab  |ff|2.50|1,234,567|%`, `7!`), a caught unsupported conversion, a list's `[a, b, c]` then `[a, c]` after an iterator `remove` with `contains` following it, a map's `{k1=1}`/`[k1]`/`[1]`/`[k1=1]` and its iterator's removal, and the boxed equality/hash/text - 202 DEX checks, up from 168. The full host suite is **`== smoke: 616 passed, 0 failed, 0 skipped ==`** (582 plus the 34 new assertions). Two defects the fixture found were fixed at the root: `System.getenv()`'s map released the keys and values it had just stored (so `containsKey` searched freed objects) and two of the new fixture fields collided with an older pass's int fields. No new compiler warnings and no debug output left behind; docs, `player/androidrt/README.md` and `docs/ANDROID.md` describe the surface. Not checked: no handheld was involved in this pass; this API surface is host-proven only.
- **An OldBits launch is deliberately unchanged — this card's own records say the Hub's menu starts a game's launcher the same way — and now writes the shell it ran under, its wrapper mark, the Hub's folders and the launcher it handed them to the port log, so the next report can settle what the Hub's menu gives the game that JukaHub's launch does not.** Reported 2026-12-03 (JH-59P4SK: OldBits - Futurama on a TrimUI Smart Pro ended after 700 ms with exit status 1 and the game's own `#5532`, while the same game starts from OldBits Hub's own menu; JH-YYCBS7 and JH-BVDGYW reported the same code). That report's own log shows the Hub launcher had already run to completion (pads mapped, `quit-watch: on`, its env printed) before the game refused, and `player/ports_nowrap.go` records the Hub's menu as giving a game's launcher "the firmware's PATH and sh ... the route that is known to work" — the same route JukaHub takes — so no launcher, PATH or shell change is made here. Every OldBits launch's generated script now writes `JukaHub: OldBits launcher under $BASH_VERSION, LBHUB_WRAP=1, folders $LBHUB_ROOT $LBHUB_MENU $LB_HUBD, launcher <path>` to stderr, which the port log keeps as the script's own output. The launch ticket step (JH-YYCBS7) stands. Backend: `player/oldbits_games.go` (`oldBitsLauncherScript`); `player/oldbits_games_test.go` builds a card, runs the generated script, and checks the line it prints. Not checked on a device: no card with OldBits Hub was attached here, so the game's own new build in OldBits Hub is still the remaining path.
- **An OldBits game started from Games → OldBits asks OldBits Hub for a fresh launch ticket before every launcher, as the Hub's own menu does.** Reported 2026-12-03 (JH-YYCBS7: OldBits - Futurama on a TrimUI Smart Pro ended after 700 ms with exit status 1, and the port log held OldBits Hub's own launcher lines and `#5532`; JH-BVDGYW and JH-EPWS95 reported the same code before) while the same game started from OldBits Hub's own menu. The Hub's per-game launcher checks the launch ticket the game needs, and the Hub's menu asks the installed Hub for a fresh one (`lbhub --sx-run <game>`) before every launcher it starts. JukaHub ran the launcher without that step, so a ticket left from an earlier start could have been stale — that is the repo's reading of `#5532`, not a proven cause. The fallback already asked for one; now the Hub's own launcher beside the games folder and the launcher the Hub's generator writes get the same step (`hubPrep` in `oldBitsLauncherScript`), exporting the Hub's three folders (`LBHUB_ROOT`, `LBHUB_MENU`, `LB_HUBD`) through which `--sx-run` finds the game and writes the ticket. A prep the Hub cannot do is printed (the port log says so) and the launch goes on, so a Hub too old for `--sx-run` never turns a start that worked into a failure; the step comes before the game's own `oldbits.env`, so a player's line there still wins. Backend: `player/oldbits_games.go`; `player/oldbits_games_test.go` pins the ticket step, with the Hub's three folders, before the Hub's own launcher, the generated one and the fallback, a card without the Hub asks nothing, and every branch's script parses with `sh -n`. Not checked on a device: no card with OldBits Hub was attached here, and the game's own code is still what says what `#5532` means.
- **Every CAPTCHA widget now says it cannot be completed here and offers a way forward, and the vendor's own markup keeps its Chrome footprint through the real load path.** Juka, 2026-12-03: "make sure no CAPTCHA panel is ever a silent dead box". A mounted widget reserved the right box and named the service, but on an ordinary form the panel was a dead end: nothing said the check would refuse the form's submit. The caption (a run inside the panel, so the page below moves by the widget's height only) now reads "<service> check. This check cannot be completed inside this browser: it needs a full browser's scripting environment." and ends with a link - the page's title, or the challenged search's own words, on DuckDuckGo Lite - so there is a way to what the form was for. An invisible widget (`data-size="invisible"`, Turnstile's execute and interaction-only appearances) reserves no box, exactly as Chrome leaves none, but gets the same sentence and link as a note where it was mounted, so a form whose only check is invisible is explained instead of looking unchecked. The caption's ink is chosen against the surface the words really sit on, so a page that authors `data-theme="dark"` over its own light container keeps dark, readable text, and a dark container gets light text. `player/webpage_captcha.go` owns the sentence (`webCaptchaCannotSentence`), the way out (`webCaptchaWayOut`), the caption style and the invisible note; the accepted mount elements stay a div, span, section or label, and the docs name the same set. Proof: `player/webpage_captcha_load_test.go` serves each vendor snippet (a reCAPTCHA v2 container with `.g-recaptcha{max-width:100%;margin:16px 0}`, hCaptcha normal and compact, Turnstile flexible, Turnstile interaction-only, an invisible reCAPTCHA) to `browseWebPageResult` - the real load path - then lays the parsed document out and asserts the panel is 304x78, 303x78, 164x144, full-width x 65 or absent, and that the paragraph after it starts at the panel's bottom; a parse test pins the invisible note and link; `TestPlaceholderKeepsItsParagraphSpacing` now covers canvas, svg, video and object in a padded paragraph; `TestCaptchaCaptionReadsOnThePagesSurface` pins both ink directions. Found and fixed on the way, as a layering defect: a widget mount's panel was recorded as the enclosing page box's own paint (a `.g-recaptcha` div's CSS gives the element no box), so the container pass replaced it with the page's background union and drew the page's colour over the widget; the panel now paints as the mount's own content inside a box of its own, so it stays visible under a body or wrapper background. Not proven: no real page was loaded from the network for this pass, the snippets are the vendors' published markup served locally; no CAPTCHA is solved, and no handheld was attached.
- **A box-shadow list is painted layer by layer, so a card, menu or dialog has the depth the page's own design gives it.** Juka, 2026-12-03: "Make sure css elements are rendered correctly and placed correctly...get as close as possible". A browser paints every outer layer of a `box-shadow` declaration; the reader kept only the first, so Tailwind's two-layer `shadow-lg`/`shadow-xl`, Material's raised cards and the common `0 1px 2px …, 0 8px 24px …` menu recipe all came out about half as deep as the page drew them. `webStyle` now keeps every visible outer layer in CSS order, up to four (`BoxShadows`, `BoxShadowCount`; an array rather than a slice, so a style copy carries no shared buffer), the parse that reads the declaration collects all of them instead of stopping at the first, and `emitBoxShadow` (`player/webpage_paint.go`) records each as a shadow rect and background entry emitted back to front, so the first CSS layer still paints on top the way a browser stacks them. The single `BoxShadow*` fields stay the first layer, so a style built in code that sets them directly paints exactly as before. Inset layers are still skipped rather than drawn outside the box. Proof: `player/webpage_shadow_layers_test.go` renders a card whose two 60px shadows fall on opposite sides and requires paper darkened on both sides (the old code left one side clean), pins that both layers are kept in CSS order, and pins that an inset-only declaration paints nothing outside its box. Docs: `player/CSS_SUPPORT.md` now says every outer layer is painted and drops the "only the first" limitation. Not checked: no page was compared against Chrome on a handheld; the evidence is the headless renderer's pixels.
- **Bot checks are read instead of replaced, and a CAPTCHA widget keeps the box Chrome gives it — in both shapes it arrives in.** Juka, 2026-12-03: "Make sure captchas work and are loaded". A challenge page used to be swapped for a card before the page was read, so Google's `/sorry` check and Startpage's Anubis verification showed none of their own words, pictures or links — the card was all there was — and the widget the puzzle lives in was dropped: a frame became an "Embedded: …" line, and the container a page mounts its widget in (`<div class="g-recaptcha" data-sitekey=…>`, which is how Google's /sorry page carries its widget) was not recognised at all, so a form's button and the words after it rode up into the space the widget had in Chrome. `player/webpage_captcha.go` now names the checks (Google's robot check, Startpage's verification, Cloudflare's browser check, hCaptcha's challenge) with markers only a challenge page carries — a title, a path, or the service's own sentence together with its widget markup — so an article quoting Google's phrase, an ordinary Cloudflare page that loads the platform script, and hCaptcha's asset hosts are not named. The loader puts one sentence above the page saying what it is (`withBrowserChallengeNote`), and a challenged search keeps the one-press way out the old card gave: a **Search on DuckDuckGo** link for the same words. The script pass is skipped on a check (`challengeScriptsResult`), because the page's own script can only fail the check — Anubis's proof of work would spend the page's whole budget on a handheld to do it. The card remains for an answer with no page to read (a 429, an empty body), `brwSearchWall` now asks `webCaptchaPage` for the same verdict and builds its card with the same `brwChallengeCard` the loader uses, so the two cannot disagree, and `brwChallengeCard` is the fallback when a named check leaves no readable text. In the page both shapes of widget reserve the Chrome box — reCAPTCHA 304×78, hCaptcha 303×78, Turnstile 300×65, Arkose 300×80, GeeTest 300×44, Yandex SmartCaptcha 300×100, a page's own captcha 300×80, the compact checkbox (164×144, Turnstile 150×140), Turnstile's flexible 100%×65, and the page's own `width`/`height` winning, with nothing reserved for an invisible widget (`data-size="invisible"`, Turnstile's execute and interaction-only appearances) — painted as a panel with its border and radius (the dark panel when the widget asks for `data-theme="dark"`), the element's own margins kept so a form's `.g-recaptcha{margin:16px 0}` moves the page as it does in Chrome, with the service named **inside** it as a run of the same block: the page below then moves by the widget's height and by nothing else, and the frame's own address is not turned into a link because it is not a page a browser opens. A container that holds the page's own picture, field or sentence is left to the page. `addCaptchaBlock` and `beginBoxBlock` share the block's painted-box fields with `addPlaceholderBlock`, the mount can be a div, span, section or label, and an ordinary map, post or form embed is still the link it was. Proof: `player/webpage_captcha_test.go` covers every provider's size, container mounts with the three negative cases (a page's own captcha drawing, a plain card, an hCaptcha asset host), the single box a mount with an inner frame produces, the four checks with their false-positive guards, the note's place before the page's words and its search link, the fallback card and the script skip; a headless fixture proves the 304×78 panel holds the service's line inside it and that the paragraph after it starts at the panel's bottom; `player/browser_engines_wall_test.go` pins that a challenge page with words is loaded and the card appears only when the page has none. Docs: `docs/BROWSER.md` (Startpage verification, Google needs a full web browser, embeds, What it cannot do) and `player/CSS_SUPPORT.md`. **Not proven:** no CAPTCHA was solved — the widget's challenge still needs a full browser's scripting environment; no real Startpage, Google or Cloudflare answer was fetched by this host's tests, so the fixtures are those pages' shapes; and no handheld was attached.
- **AndroidRT runs the arithmetic, randomness, clock and Intent/Bundle traffic a Java app does at startup and in normal operation, so a title that seeds a `Random`, asks `Math` for a value or passes an extra no longer gets null or garbage.** Juka, 2026-12-03: "keep improving AndroidRT. We want to be able to run as many of the android apps as possible... so please keep adding support for java based apps too". `player/androidrt/src/jnibase.c` now implements four APIs on the objects the runtime already exposes, each added to the existing method table so real DX-compiled bytecode resolves it. `java.lang.Math`: `abs`/`min`/`max` for int, long, float and double with Java's edge cases (`Math.abs(Integer.MIN_VALUE)` stays `MIN_VALUE` instead of being undefined behaviour, `max`/`min` keep a negative zero where Java does and let NaN win), `floor`/`ceil` with signed zero, `round` on float and double with Java's tie-up rule and saturation at the type's limits, `sqrt`/`pow`, the trigonometry (`sin`/`cos`/`tan`/`asin`/`acos`/`atan`/`atan2`), `toRadians`/`toDegrees`, `floorDiv`/`floorMod` (a zero divisor throws `ArithmeticException`), and the `PI`/`E` fields — with `Integer.MIN_VALUE`/`MAX_VALUE` now real static fields rather than a silently failed initialiser. `java.util.Random`: Java's own 48-bit LCG (`0x5DEECE66D`, `next`, `nextInt(bound)`'s rejection sampling, `nextLong`, `nextDouble`, `nextFloat`, `nextBoolean`, `setSeed`) so a seeded stream is exactly the device's, because an app reseeds and compares. `java.util.Date`: a millisecond instant with `getTime`/`setTime`, `new Date()` reading the clock, and Java's `toString` shape (`EEE MMM dd HH:mm:ss zzz yyyy`). `android.os.Bundle`/`android.content.Intent` extras: typed `put*`/`get*` for String, int, long, boolean, float, double and `String[]` (boxed into the runtime's own `Integer`/`Long`/`Boolean`/`Float`/`Double`, or stored as the String/array itself), `getString(name, default)`, `containsKey`, `size`/`isEmpty` for a Bundle and `hasExtra`/`getExtras` (a new Bundle carrying a copy)/`putExtras` for an Intent, so the old always-null answer for those types is gone; a `Serializable` that is not a String, and a `Parcelable`, throw a catchable `ClassCastException`/`UnsupportedOperationException` from the app's own method, logged once, instead of a silently wrong value. Proof is real DEX bytecode through the interpreter, not a C helper: `tests/smoke/mkdex.py` builds the fixture's `onCreate` from the instruction encodings DX/D8 emit and `tests/smoke/dexvm_test.c` reads back 60 new values (168 checks, up from 108) — `Math.abs(Integer.MIN_VALUE)`, the negative zeros, `round`'s ties both ways, `Random(42)`'s exact nextInt/nextInt(100)/nextLong/nextDouble/nextFloat/nextBoolean with a reseed replaying it and `setSeed(7)` restarting it, `Date`'s epoch/`setTime`/clock/`toString`, and a Bundle and an Intent each filled and read back with Java's defaults, `containsKey`/`hasExtra`, a non-String `Serializable` caught by the fixture's handler with the instruction after it provably skipped. `tests/smoke/run-smoke.sh` asserts each of those. Building the fixture also found and fixed three genuine encoding bugs that had been hiding the runtime's behaviour (`sput-wide` was emitted as `sput-object`, `neg-double` read v0 instead of its source, and a 42 literal was spelled as a four-bit `const/4`); `const/4` now refuses an out-of-range literal instead of truncating it. No new compiler warnings and no debug output left behind. The suite is **582 passed, 0 failed, 0 skipped** (523 plus the 59 new assertions); docs, `player/androidrt/README.md` and `docs/ANDROID.md` describe the new surface. Not checked: no handheld was involved in this pass; this API surface is host-proven only.
- **AndroidRT parses and formats a Java app's text, so a startup that splits a config line or reads a number out of it works instead of throwing or answering null.** Juka, 2026-12-03: "keep improving AndroidRT. We want to be able to run as many of the android apps as possible... so please keep adding support for java based apps too". Almost every Java/Kotlin startup does `line.split(",")`, `text.replace(" ", "")`, `a.compareTo(b)` or `Integer.parseInt(...)`, but `java.lang.String` had only the simplest methods and the boxed types had no parse/format helpers. `player/androidrt/src/jnibase.c` now adds them on the same String object's UTF-16 text: `split(String)`/`split(String,int)` on a literal separator with Java's rules (trailing empty pieces drop unless the limit is negative, the leading and interior empties are kept, `"a,b,,".split(",")` is two pieces and with limit -1 is four) — a separator Java's `Pattern` would read as a regular expression stays a catchable `UnsupportedOperationException` logged once instead of a wrong answer, never a crash; `replace(char,char)`, `replace(CharSequence,CharSequence)` (literal, with Java's insertion for an empty target), `concat` (NPE on null, as Java), `compareTo` (UTF-16 order), `lastIndexOf(String)`, `indexOf(String,int)`, `toCharArray()` and the static `String.valueOf(char)`; and the boxed conversions `Integer.valueOf(String)` (with `NumberFormatException` for bad text and NPE for null), `Integer.toHexString`, `Long.valueOf(String)`, `Long.toString(long)` and `Boolean.toString(boolean)`. Proof: `tests/smoke/dexvm_test.c` asserts `"a,b,,".split(",")` = 2 pieces with the first `a`, `",a,b"` = 3 (the leading empty piece), the limit -1 form = 4 (the trailing empties), the regex form caught by the app's own handler (1, and the next instruction never ran), `"Hello".replace('l','L')` and `.replace("ll","LL")` = `HeLLo`, `"ab".concat("cd")` = `abcd`, `"apple".compareTo("banana")` = -1, `"Hello".lastIndexOf("l")` and `.indexOf("l",3)` = 3, `toCharArray()` = 3 code units with `[1]` = 98 (`b`), `"Z"`, `Integer.valueOf("42")` = 42, `Long.valueOf("-7")` = -7, `Integer.toHexString(255)` = `ff`, `Long.toString(9)` = `9` and `Boolean.toString(true)` = `true` — 20 new assertions, the DEX suite at **108 checks** — the store fixtures are regenerated. Found and fixed on the way, as fixture correctness rather than runtime relaxation: the fixture's `aget` opcode is the 32-bit `aget`, so an object array needs `aget-object` (0x46), now `Asm.aget_object`; and `replace(CharSequence,CharSequence)` read its arguments one slot too far, which the run caught. The virtual-mouse touch controls, Select+L2 Juka chord and Xbox360 mapping are untouched and still asserted. Not checked: no real title on a handheld was run for this pass.

- **AndroidRT runs a Java app's `HashMap`, so a lookup table built in `onCreate` keeps its keys and values instead of answering null.** Juka, 2026-12-03: "Continue the user's mission: keep improving AndroidRT so that it is able to run more and more android apps". A Java/Kotlin startup stores settings, caches and counters in a `HashMap`; the class did not exist in AndroidRT's framework, so `map.put(k, v)` returned null and the next `map.get(k)` threw. `player/androidrt/src/jnibase.c` now implements it on the same payload pattern as `HashSet`/`ArrayList`/`StringBuilder` (same class table, same call/method machinery): a real hash table that starts at 16 slots and grows at 0.75 occupancy, so every key stays reachable past the resize, with keys and values as retained references. Java's behaviour is kept where apps notice it: `put` answers the previous value (null for a new key) and a repeated key overwrites instead of growing, `get` answers null for a missing key, `remove` answers the removed value, `containsKey`/`containsValue`/`size`/`isEmpty`/`clear` work, a null key is one key as HashMap allows, and `keySet()`/`values()`/`entrySet()` iterate what is in the map — `entrySet()` yields real `java/util/AbstractMap$SimpleEntry` objects (`getKey`/`getValue`/`setValue` writing through the map) behind the `Map`/`AbstractMap`/`Map$Entry` class chain. Key equality is the framework's own `jsetSame`, so an equal-but-distinct `String` instance finds its entry, boxed `Integer`/`Long`/`Boolean`/`Float`/`Double` keys compare by value, and an equal `Integer` and `Long` stay separate keys; the hash mixes the class name and the same value, so it agrees with that equality. Proof: `test/Maps.run()` is called from the real `test.HelloActivity.onCreate` and `tests/smoke/dexvm_test.c` asserts the previous value from a new and a stored key, the replaced value, the size after the overwrite, the null key's get, `containsValue`, the removed value, the null get and `containsKey` after the removal, a boxed key found by value, an equal `Long` refused, an equal-but-distinct `String` instance found, a key past the 16-entry resize, the 22-key size, 22 keys from `keySet`, 22 entries and their 52 characters from `entrySet`, and `clear`/`isEmpty` — 22 new assertions, the DEX suite at **88 checks** — the store fixtures are regenerated and the runner/fixture logs report `bound 14 classes (24 with bytecode)`. Two fixture bugs found and fixed on the way (not runtime relaxations): `const16` instead of `const4` for keys above 7 (the four-bit literal is sign-extended, so 13 became -3) and the same for the resize loop's literals. The virtual-mouse touch controls, Select+L2 Juka chord and Xbox360 mapping are untouched and still asserted. Not checked: no real title on a handheld was run for this pass.

- **AndroidRT runs a Java app's `StringBuilder` and `ArrayList`, so a startup that builds a message or a list no longer fails on its first call.** Juka, 2026-12-03: "Continue the user's mission: keep improving AndroidRT so that it is able to run more and more android apps". Kotlin compiles every `"text $value"` template to `new StringBuilder()` + `append`/`toString`, and almost every Java/Kotlin `onCreate` builds a list, but neither class existed in AndroidRT's framework: they were phantoms that answered null, so `sb.toString()` or `list.add(x)` left the app with a null and the next call threw. `player/androidrt/src/jnibase.c` now implements both for real, with their state in the object payload the runtime already uses for `HashSet`: the text as UTF-16 (String's own representation) with `append(String/Object/char/int/long/boolean/float/double)`, `length`, `charAt`, `setLength`, `reverse` and `toString`, and the list as a growable array of retained references with the `List`/`AbstractList`/`AbstractCollection`/`Collection` chain — `add`, `get`, `set`, `size`, `isEmpty`, `contains`, `indexOf`, `clear`, `remove(Object)` and `remove(int)`, plus its own `java/util/ArrayList$Iterator` (`hasNext`/`next`). Java's behaviour is kept where apps notice it: a null element is a real element (a null `String` appends `"null"`, as `String.valueOf` does), a boxed primitive prints its own text, an object appends its `toString()`, `remove(int)` returns the removed element, and `get`/`set` out of range throw `IndexOutOfBoundsException` instead of answering a default. Found and fixed alongside: `tests/smoke/mkdex.py`'s `enc_string` wrote a string index as a uleb128 where the DEX `value_arg` is the index's byte length, so once the fixture grew past 127 strings the concat recipe call site mis-decoded as `VerifyError` (a 137 whose continuation byte was read as the next item's type). Proof: `test/Texts.run()` is called from the real `test.HelloActivity.onCreate` and `tests/smoke/dexvm_test.c` asserts `sbText` = `abA7`, `sbLen` = 4, `sbReversed` = `7Aba`, `listSize` = 2, `listGet` = `yo`, `listHas`/`listRemoved`/`listAfterRemove` = 1, `listIterHas` = 1, `listIterNext` = `yo`, `listIterDone` = 0 — 11 new assertions, the DEX suite at **66 checks** — the store fixtures are regenerated and the runner/fixture logs report `bound 13 classes (23 with bytecode)`. The virtual-mouse touch controls, Select+L2 Juka chord and Xbox360 mapping are untouched and still asserted. Not checked: no real title on a handheld was run for this pass.

- **AndroidRT runs a Java lambda's call site, so a listener, a `Runnable`, a `Comparator` or a stream registered at startup works instead of throwing.** Juka, 2026-12-03: "Continue the user's mission: keep improving AndroidRT so that it is able to run more and more android apps". D8 compiles every lambda and method reference in Java 8 code into `invoke-custom` through `java.lang.invoke.LambdaMetafactory.metafactory`, and the DEX interpreter refused it by name, so an activity that registered a click listener, posted a `Runnable`, sorted with a `Comparator` or used a stream threw before it started. `player/androidrt/src/dexvm.c` now builds the object the call site describes instead of a stand-in: a synthetic class per call site (cached by DEX and call-site index, so a call site in a loop shares one class) whose super is the functional interface the call site's type names, with the SAM method declared on it and a C trampoline, and one instance per execution whose captured values travel in the object's payload (objects retained and released with it, primitives in their own width). Invoking the SAM method dispatches like any other method: it resolves the implementation handle (static, captured-receiver, captured-argument or direct instance method) and runs that method's own bytecode through the JNI object model — for a bound method reference the receiver is the first captured value, for an unbound one (`String::length`) it is the SAM's first argument — with the arguments and the return adapted the way the metafactory contract adapts them: a reference to a primitive unboxes through `Integer`/`Long`/`Float`/`Double`/`Boolean`, a primitive to a reference boxes through their `valueOf`, and primitive widening converts, so a stored or passed lambda keeps working when it is invoked again. Shapes this runtime cannot honour stay a catchable refusal in the app's own method, logged by call site (no crash and no silent wrong value): `altMetafactory`'s serializable/marker form and a constructor implementation handle. Proof: `tests/smoke/mkdex.py` emits the five D8 shapes as real call sites (method type and method-handle encoded values included) and a `test/Lambdas.run()` class the real `test.HelloActivity.onCreate` calls — a no-capture static lambda, a captured-argument lambda stored in a field and invoked twice, that object passed to another method, a captured receiver's instance method called through the interface, `String::length` as a boxed `java.util.function.Function`, and an `altMetafactory` call site; `tests/smoke/dexvm_test.c` asserts the observable results (`lambdaTicked` 1, `lambdaApplied` 8, `lambdaAgain` 10, `lambdaUsed` 4, `lambdaHits` 1, `lambdaLen` 5) and the contained refusal (`lambdaBlocked` 1, `lambdaOk` 0) — 8 new assertions, the DEX suite at **55 checks** — the store fixtures are regenerated (`java-fixture.apk`, `native-base.apk`) and the runner/fixture logs now report `bound 12 classes (22 with bytecode)` — and the full host suite is **`== smoke: 470 passed, 0 failed, 0 skipped ==`**. The virtual-mouse touch controls, Select+L2 Juka chord and Xbox360 mapping are untouched and still asserted. Not checked: no title on a handheld was run for this pass.
- **AndroidRT runs a Java app's string concatenation, so a startup that builds a message no longer aborts.** Juka, 2026-12-03: "Continue the user's mission: keep improving AndroidRT so that it is able to run more and more android apps". D8 compiles every `a + b` in Java 8 code into `invoke-custom` through `java.lang.invoke.StringConcatFactory`, and the DEX interpreter threw `UnsupportedOperationException` by name for that opcode, so an activity that built a message, a log tag or a file name threw before it started. `player/androidrt/src/dexvm.c` now reads the two tables the DEX header does not name (`call_site_ids` and `method_handles`, reached through the `map_list`), decodes a call site's bootstrap method handle, name, method type and static arguments, and executes both `StringConcatFactory` bootstraps for real: `makeConcatWithConstants` walks the recipe (`\u0001` is the next argument, `\u0002` the next constant, every other character literal text) and `makeConcat` concatenates every argument in order. Each argument is converted the way `String.valueOf` converts it — a `String` is itself, a `char` is one character, an object is `String.valueOf(Object)` (its `toString()`, or `"null"`), a number is the runtime's own `String.valueOf(int/long/float/double/boolean)` — so Java answers rather than a C guess. The result is a real `java/lang/String` (UTF-16, encoded to modified UTF-8) in the calling method's register. A bootstrap this runtime cannot run is still refused, but as an `UnsupportedOperationException` in the app's own method (that round a lambda's `LambdaMetafactory` needed a `MethodHandle`; the newer entry above now runs it), logged by call site, so the app's `try/catch` contains it and the instruction after it never runs: no abort and no silent no-op. Proof: `tests/smoke/dexvm_test.c` loads a real DEX whose `test/Concat.run()` is called from `test.HelloActivity.onCreate` and carries D8's three shapes — a recipe call site, a `makeConcat` call site and a refused lambda call site; `tests/smoke/mkdex.py` now emits `call_site_ids`, `method_handles`, their encoded arrays, both map entries and the `invoke-custom`/`const-string`/`sput-object` instructions. Four new assertions read the concatenated strings back through the Java environment (`"s=hi n=7"` and `"xy"`) and pin that the lambda call site was caught (`lambdaBlocked` 1) while the next instruction never ran (`lambdaOk` 0); `run-smoke.sh` asserts all four. Full Ubuntu 24.04 suite: **464 passed, 0 failed, 0 skipped** (460 before, plus the four). The virtual mouse's Menu toggle, the Select+L2 Juka chord and the Xbox 360 mapping are unchanged and still asserted. Not checked: no real Java APK carrying a `StringConcatFactory` call site was run on a handheld — the fixture is the host proof — and a lambda call site still cannot run.
- **The AndroidTV work starts from a measured dependency graph, and the plan says what it needs.** The AndroidRT evolution for a SmartTube-class app asks three workstreams (media, WebView, Leanback) to be built on facts, not on the app's description, so SmartTube 32.80's published arm64 APK (26,782,777 bytes, SHA-256 `c1e1dfdf51aeadf7dc90a27ee2e28bd885dad6a4991d4b8084045a4e3a8f7ad4`, `targetSdk` 34, 24 activities) was read by a new standard-library tool (`tools/smarttube-deps.py`): three DEX files (27.4 MB, 25,053 referenced classes, 23,404 defined, 160,698 class+method names), four native libraries (28.2 MB) and **no video decoder of any kind**, 1,082 `android.*` classes (7,151 class+method names; `View` 325, `Surface` 5 including `lockCanvas`), Leanback 829 and the Amazon ExoPlayer fork (`AmznExoPlayerLib/2.10.6`), and no NativeActivity. `docs/dependency_report.md` is the technical specification — the framework surface by package and workstream, the vendored versions the APK carries (AppCompat 1.2.0, Core 1.9.0, Material 1.5.0, Room 2.5.0, WorkManager 2.9.1, Cronet 105.0.5195.68, coroutines 1.7.3), the native imports (`libcronet` needs `ALooper` and `_ctype_`; `libglide-webp` needs `libjnigraphics` and GNU `libstdc++`; `libj2v8` is 20.5 MB with 103 `Java_*` natives), and the two measured gates: `targetSdk` 34 against the runtime's `SDK_INT` 28 (with the API-30 calls already measured), and the missing decoder. `docs/ANDROIDTV_ARCHITECTURE.md` is the design: the Surface buffer queue and in-process composition, the `MediaCodec`/Cedar helper process, WebView in its own process with a length-prefixed IPC protocol (including `addJavascriptInterface` and cookie mapping), the View/Canvas/Leanback layer with the APK's own Roboto faces, memory targets, and A1→A5, B0→B2, C1→C3 stop gates. Baseline: the host smoke suite was re-run under WSL — **452 passed, 0 failed, 0 skipped** — and the 25-title device baseline was recorded, not re-run. Not checked: no TrimUI was attached, so no decode rate, frame rate or memory number is a device measurement, and no runtime code was written.

- **OldBits games get the handheld to themselves on the 1 GB handhelds: JukaHub closes while one plays and comes back when it ends, and the game's launcher runs with `LBHUB_WRAP=1` at nice −19, as OldBits Hub's own menu runs it.** Juka, 2026-12-02: "LBHUB_WRAP continue to use but make sure to optimize it and try to squeeze out ram as much as possible...we want performance speed". OldBits Hub's menu starts a game's launcher with `LBHUB_WRAP=1 LB_NO_INTRO=$GAME_NOINTRO nice -n -19 bash "$GAME_SH"` (line 142 of `OldBits Hub.sh`, as JH-AN6U7W's report quotes it). The launcher scripts JukaHub writes in `Ports/OldBits` run the Hub's launcher (the one beside the games folder, or the one the Hub's generator writes) with that line: `LBHUB_ROOT`, `LBHUB_MENU`, `LB_HUBD`, `LB_NO_INTRO=1` and `LBHUB_WRAP=1`, which stays (an unreleased change had taken it out, and stripped it from the launch's environment, on a guess from JH-BVDGYW that the Hub's launcher refuses it; the Hub's own menu sets it), and the game gets the Hub menu's priority, nice −19, wherever the shell may raise it (BusyBox's `nice` stops without running anything when it may not, so it is tried once on `true`); the fallback that runs the game's binary itself uses it too, and Heavy-game boost no longer renices an OldBits game's process group to −5 after the start, which could land after that line and pull the game back. The Hub's launcher generator runs only while its launcher is not there yet, not on every start until the library's next scan. The script no longer stops SSH itself: its `pkill`, its 0.3 s wait and its exit trap went — the trap started `sshd` and `dropbear` by bare name after every game, an SSH server the player had turned off included. JukaHub ends SSH before every OldBits start (the game's launcher refuses to start while it runs, JH-QH8R5Q) and starts exactly what it ended again afterwards: `portreclaim.go` beside JukaHub, the hand-off below otherwise. On a handheld where ports are short of memory (1 GB: Smart Pro, Brick) with **Heavy-game boost** on, an OldBits game started from JukaHub takes the screen hand-off hakuX's Xbox games take (`player/oldbits_handoff.go`), so JukaHub's own 110–140 MB resident (JH-K7NKHB, JH-AN6U7W) and its parked main loop are gone while the game plays. Before JukaHub quits it stops SSH — even with a connection open — and, with *Free memory for apps & games* on, the other idle servers, writing what starts them again to `/tmp/jukahub-handoff-restore.sh` first (not launch.sh's `LAUNCH_RESTORE`, which runs as soon as JukaHub has gone, before the game); it brings parked cores online, raises the GPU and memory clocks and the card's read-ahead (put back by the next start) and switches the swap on if this boot has not. The hand-off script waits for JukaHub to be gone, drops the page cache JukaHub left and compacts memory, keeps the kernel's console log level at 1 and RCU grace periods expedited for the game's length (JukaHub's exit puts back the stock level 8, at which every driver message goes out of the serial port while the driver waits), gives the CPU the performance governor, and runs the launcher exactly as a start beside JukaHub would — the firmware's own sh, PATH and environment — with its output in the port's own launch log after JukaHub's notes. When the game ends, a stop signal ends the hand-off or JukaHub does not close, the servers start again (JukaHub's next start runs a restore script still left). JukaHub then starts again, credits the time played, opens Games → OldBits on the game and, for a start that did not get going, shows the port's launch card from that log (the game's own `#<code>`, the Hub launcher's `game ended rc=` line, the game's `log.txt`). While JukaHub is closed the game has no JukaHub in-game menu or hotkeys: OldBits' own launcher watches for its quit, as when the Hub's menu starts it, so a game that would run through JukaHub's own fallback (no Hub launcher and no generator, hence no quit watcher) starts beside JukaHub instead, whose in-game menu can end it. Every boosted hand-off (an Xbox game in hakuX, a PSP game) now gets the page-cache drop and the kernel values too. Beside JukaHub, Heavy-game boost no longer syncs, drops and compacts the page cache a second time a second into a port's loading when the port's own clean-up (`prelaunch.go`) did it just before the start (`page cache already dropped for this start`). Heavy-game boost off, a 2 GB handheld or a JukaHub started by hand keeps the start beside JukaHub. Backend: `player/oldbits_games.go`, `player/oldbits_handoff.go` (new), `player/hakux_handoff.go`, `player/launchroom.go`, `player/launchroom_linux.go`, `player/ports.go`, `player/ports_env.go`, `player/ports_nowrap.go`, `player/xboxboost.go`; `oldbits_games_test.go`, `ports_nowrap_test.go` and `hakux_test.go` follow. Static checks only (whole-package gocheck on both GOOS with tests, alignchk, importchk; the launcher scripts and the hand-off script run under dash and BusyBox with stand-in launchers); not yet run on a handheld.
- **JukaHub can hand an APK to the Android Translation Layer, so a Java app gets a real Android window instead of startup-only.** Juka, 2026-12-03: "we need JukaHub to launch android..look at other repos if needed". AndroidRT runs native NDK code and a Java activity's startup but has no View layer or hardware video decoder, which is exactly why SmartTube-class apps could not open. The Android Translation Layer (https://gitlab.com/android_translation_layer/android_translation_layer, GPL-3.0-or-later) is the other project that runs APKs on GNU/Linux: Android framework APIs over GTK4 plus a standalone ART and `bionic_translation`, no binder device and no container — the lightest route to a real Android window on a Linux handheld. JukaHub ships none of it and now drives a copy the owner installs: `JUKAHUB_ATL` (binary or folder), then `Apps/AndroidTL`, `Apps/android-translation-layer`, `Apps/ATL`, `Apps/JukaHub/data/androidtl` on the card, then `android-translation-layer` on `PATH`. Where one is found, the APK sheet gets **Run with ATL** and so does the pre-launch notice a Java-tier APK shows from the Store, the Games Library and the Game Profiles panel — beside the existing Close / Start it anyway, with one sentence saying ATL starts it as an ordinary program whose support is app by app. It is started the way ATL's own README does it — `android-translation-layer <apk> -l <activity>`, the manifest activity with dots as slashes and no `-l` when the launcher is unknown — in its own process, with its output in `androidatl.log` in JukaHub's data folder (`player/androidatl.go`, `atlRuntimeFind`/`atlCommandLine`/`atlLaunch`). Nothing starts until the button is pressed. The paths it may run from come from the same scan verdict, so `JUKAHUB_ATL` pointing at nothing means "no ATL" rather than a silent PATH fallback. Backend: `player/androidatl.go`, the buttons in `player/apkstore.go` (`apkStoreOpenAPK`, `apkStoreLaunchAsk`); `player/androidatl_test.go` drives a real Java-tier fixture APK (binary AXML, `app.smarttube.fdroid`) through the notice with a recording spawn seam: three buttons, the ATL sentence, **zero spawns and no AndroidRT start before the press**, then exactly one spawn whose argv is the fixture's APK and its slash-form activity, and the Store sheet offering the same button. `go test . -count=1`, `go vet .` and `gofmt -l` pass. **Not proven:** no ATL binary exists on this host and no handheld run happened — what is proven is detection, the sheet, the argv and the log; ATL needs a device build (GTK4, Wayland/X11, GPU, Java) and its app compatibility is app-by-app, so SmartTube itself is still untested and unclaimed.
- **Apps, ports and games get the handheld's memory: idle servers and JukaHub's helpers stop while one runs, the swap is on before it starts, and everything comes back when it ends — after a crash too.** Juka, 2026-12-02: "Improve launching and improve memory allocation when launching 3rd party apps...make sure swap space is used and all processes that are not necessary are killed (and enabled back when quit or crashed)". Every program JukaHub starts — Apps, the App Center, ports, Windows programs under Wine, Android games, emulators, library games — passes the screen hand-over (`gamesuspend.go`), and the new **Settings → Games & emulators → Free memory for apps & games** (`launchFreeMemory`, on by default on the 1 GB TrimUI handhelds) takes part there once per stretch of play (`player/launchroom.go`). Before the program starts, apps and games left running by an earlier run end (the *Close all apps & games* rules), and the firmware's idle background servers — SSH (`dropbear`, `sshd`), FTP (`ftpd`, `vsftpd`, BusyBox `tcpsvd` running `ftpd`), Telnet, Samba, SFTPGo, File Browser and a Syncthing that is not JukaHub's — stop until it ends; a server with a connection open to it (read from `/proc/net/tcp`) is in use and stays. Each one's program, arguments, folder and environment are kept and written into `/tmp/jukahub-launch-restore.sh` before anything is signalled. Beside the start the swap goes on (below), `vm.watermark_scale_factor` goes from the kernel's 10 to 100 so kswapd keeps about 10 MB free ahead of the program's allocations (with zram, swappiness 100 too), JukaHub's own Syncthing stops (it only waited for games before), its idle helpers go (Piper, the speech recognizer unless "Hey Juka" keeps it, the offline AI server, the video prefetch, the media scan), and its Go heap is handed back and held at GOGC 25 while the program runs; at the first parked frame JukaHub's textures and caches are emptied and the page cache dropped and compacted (a library game the handheld plays with room to spare only trims them, so the menu is back at once). Three seconds after the last program ends — quit or crash — the script starts each server again from its own command line and environment, in the system's mount namespace (unless it is already back), puts each kernel value back where it still holds what was written, and JukaHub's collector and Syncthing come back. If JukaHub quits during the app its exit hook does it, if JukaHub is killed `launch.sh` runs the script once JukaHub is gone, and a script still there runs at JukaHub's next start. One `mem: free memory for …` line per start says what stopped and how much memory there is, one per end what came back. **The swap is used from the first launch:** a launch no longer waits for the quiet moment two minutes after start — zram, or a swap file already on the card, goes on as the program starts (`memSwapLaunch`) — and a launch never starts writing the swap file any more (the library, the Emulators page and the heavy-game boost used to start a 3.8 GB card write that the game's start then cut and threw away); a write a game pauses keeps its part and carries on from its last 16 MB at the next quiet moment, so the file gets finished even for someone who plays straight away. The stock TrimUI kernels have no zram, so there it is the card file. **Video memory (VRAM) on Auto** now does what its documentation said: a game that takes the screen with under 260 MB free on a 1 GB handheld gets JukaHub's textures emptied and its helpers stopped (`vramAutoRoomMB`). Backend: `player/launchroom.go`, `launchroom_linux.go`, `memswap.go`, `memswap_linux.go`, hooks in `gamesuspend.go`, `main.go`, `setmodel.go`, `syncthing.go`, `vram.go`, `memfree*.go` and `launch.sh`; `launchroom_test.go` covers the `/proc/net/tcp` reader, the server pick, the restart command lines, the script's quoting and the path `launch.sh` runs it from, `memswap_size_test.go` the resume. `JUKAHUB_LAUNCH_ROOM=0` turns it off for a run. Not checked on a handheld.
- **AndroidRT runs a Java/Kotlin app's own startup bytecode, so a Java activity is no longer refused before it starts.** Juka, 2026-12-02: "we need to be able to launch as many android apps as possible on JukaHub...maybe try to get java and able to run android apps by intersecting android calls?". The runner used to classify a framework Activity with no native entry as "Java bytecode, nothing to start" and exit 3. `player/androidrt/src/dexvm.c` now parses the APK's `classes*.dex` into the JNI object model and interprets the launcher activity: fields, virtual/direct/static calls, arrays, exceptions with catch handlers, static initialisers, `System.loadLibrary` from the staged `lib/<abi>` (so the library's `Java_*` exports answer native methods), encoded static values and the `onCreate`/`onResume`/`onPause`/`onStop`/`onDestroy` lifecycle. It is taken only when the activity has no native entry and its class is in the DEX; `ANDROIDPAK_JAVA=off` disables it and `ANDROIDPAK_JAVA_SECONDS` (default 10, 0 waits) bounds a title that never calls `finish()`. What it is not: a UI. There is no View/Canvas/Resources layer, so the activity starts and initialises but cannot draw; a lambda's `invoke-custom` call site (`LambdaMetafactory`), MethodHandles (`invoke-polymorphic`) and classes defined at runtime remain unsupported (D8's `StringConcatFactory` concat call sites do run — see the newer entry above), and Java threads are not scheduled (`Thread.start` is absent). The store now accepts a Java-only APK from **Your APKs** as **Java startup only — no screen yet**: it gets a profile with an empty `mainLib`, an explicit `javaOnly` marker and Play starts its startup code, but it is never presented as full app support and the catalogue-install path still refuses to install a Java-tier download. On the normal launch path that `javaOnly` marker keeps `ANDROIDPAK_MAINLIB` empty even when triage still sees libgdx helpers; the helper travels separately in `ANDROIDPAK_JAVA_HELPER`, so the runner can probe it for `SDL_main`/`nativeRunMain` and adopt a genuine native SDL shell, while pure Java keeps the interpreter and its `System.loadLibrary` resolves under `lib/<abi>`. A Java activity that is a shell over the APK's own SDL (Meritous, Minetest) still takes its native start: the runner probes the main library for `SDL_main`/`nativeRunMain` before it chooses the interpreter, so Tier 2 did not turn those titles into startup-only ones. The real measured run is Shattered Pixel Dungeon 4.0.3: its constructor completes, `onCreate` runs 24 interpreted calls and 236 bytecode ops, then stops at `java/util/regex/Pattern.compile(Ljava/lang/String;I)` with `NoSuchMethodError` and exit status 1. An earlier run also stopped on `java/util/HashSet`; that class is now real (`add`/`contains`/`remove`/`size`/`isEmpty`/`clear` and an iterator, with string-content and boxed-value equality), and the same run executes past its set-up (this is the tested core, not the whole class: `HashSet(Collection)`, `addAll`, `removeAll` and `toArray` are not implemented). `Pattern.compile` is the next measured item: the APK's method table references `Pattern.compile(String)`, `Pattern.compile(String,int)`, `Pattern.matcher`, `Pattern.split`, `Matcher.find`, `Matcher.group`, `Matcher.matches` and `Matcher.reset`, and the run stops at the first compile before any match; a minimal supporting surface would be those methods over the simple version-check patterns the APK carries, not a full regex engine. `java/util/Random` is also reported unknown, but its null result does not stop this startup. That run fixed three real-APK defects on the way: the 35c static-call count now comes from the opcode (a framework `method_id` carries no access flags), a `String[]` passes `check-cast` to `Object[]`, and `Activity.getPackageManager()`/`PackageManager.getPackageInfo` answer a real `PackageInfo` instead of null. A later audit found that the 35c five-register cap was also being applied to `filled-new-array/range`; that form carries an 8-bit count, and the six-word array-literal regression now covers it. Tests: a real generated DEX in `player/androidrt/tests/smoke/dexvm_test.c` (56 assertions: loop, array sum, a six-word filled-new-array/range, a wide filled-new-array, allocation/override, wide argument, int-to-byte sign extension, caught throw, caught 1/0, a typed handler ahead of a catch-all, static values, a malformed 35c count, a NULL allocation, an unsupported opcode, a failed `<clinit>`, array covariance, a framework static invoke, a package-manager lookup, a packed-switch payload and the HashSet add/size/contains/duplicate/remove/isEmpty/boxed-equality/iterator/clear/exhaustion results), the runner's end-to-end Java launch in `run-smoke.sh`, an opt-in Go test (`JUKAHUB_REAL_APK=<path>`) that takes the real APK through analyze → Java verdict → profile → stage, and `player/apkstore_launch_test.go`. Its default `TestApkStoreJavaProfileLaunchesRealChild` builds the host runner and a helper library from `androidrt/src` source (WSL on Windows, local `cc` on Linux), adds the repository `androidrt/tests/store-fixtures/java-fixture.apk` through the store, reads its profile back from the Games catalog, launches it through `launchGameProfile` (the Play path, including staging, pre-flight, PID tracking and the profile log), and checks the child's exact staged `libdir=.../lib/arm64-v8a`, empty main library and exit 0. `TestApkStoreNativeProfileLaunchesRealChild` builds `native-base.apk` (a NativeActivity manifest) plus `libfixture.so`, takes it through the same store/profile/Play path, and asserts the child's own `NATIVE_FIXTURE mainlib=lib/arm64-v8a/libfixture.so` and staged-root lines; the focused native environment assertion (base name must never be exported) stays in the Java test. `TestApkStoreRealShatteredPixelDungeonLaunch` remains opt-in and records the same `Pattern.compile` stop, 24/236 counts and exit 1. The default fixture tests need no `JUKAHUB_*` variables; a host with neither WSL nor a local Linux toolchain fails them loudly rather than skipping. The host smoke suite is 452 passed, 0 failed, 0 skipped with the Meritous corpus APK present (440/0/1 and exit 2 without it). The full Go suite still has unrelated platform/external skips (F-Droid live, glibc, Windows-only SSH/FTP/PPSSPP/launcher cases); see docs/ANDROID.md for the named list. Not checked: a Java-only APK on a handheld — there is no attached device and no View/Canvas layer, so even a startup that gets further would not draw.
- **A netplay room can be sent through Chat, and joined from the message.** Juka, 2026-12-02: "implement a way to join multiplayer through chat...maybe for some games like retroarch you can send invite link". RetroArch has no invite link of its own — its lobby and relay need the host, port and core typed or browsed — while community netplay hubs (remz.ca's Netplay Hub among them) already work by posting their own join link into Discord and starting RetroArch when a player presses it. JukaHub had the link and everything behind it (`jukahub://netplay?host=…&port=…&game=…&core=…`, built by `netplayInviteLink`, resolved and launched by `netplayJoinInvite`/`netplayLaunch`), but no way to send it through Chat: the "Share an invite" sheet offered only the phone companion and a QR, and a message carrying the link got no action at all because it is not an http link. Now the sheet's **Send to chat** posts "Netplay: <game>" and "Join game in JukaHub: <link>" to community Chat (a relayed host's session travels with it, so it can be joined across networks), and any message holding that link — on its own line, inside the sentence, or pasted alone — gets a **Join game** button in its action bar. Pressing it resolves the game and core from this device's library exactly as a room in the Netplay panel does, then starts RetroArch netplay; a guest without the game or the core gets the reason in a toast instead of a silent nothing. The message text is the shape the reader looks for (`netplayChatMessageText` / `chatNetplayInviteFromMessage` in `player/netplay_invite.go`), the button is in `chatSelectionActions` (`player/chatactions.go`), and the share button is `netplayShareInviteToChat` in `player/netplay_ui.go`. `player/netplay_invite_test.go` round-trips a hosted plan through the chat message and back into a room (host, port, game, core, nick), reads a link pasted alone with a full stop after it, and pins that a voice invitation or a bare address is not taken for one, and that the action bar offers Join game on the invite message and on no other. Not checked: two devices in a chat room (no Discord session or second handheld here, and the tests never post), so the join itself ran only as far as command construction.
- **An emulator the firmware will not run says why, instead of only that the game closed.** A launch script that starts its emulator and is refused — `sh: ./mgba: Permission denied` after the emulator folder was copied through a PC or unpacked on Windows, which loses the executable mark, or `cannot execute binary file: Exec format error` for a build made for another processor — left the launch card with nothing but the script's last lines. The port log reader has had both findings for a while; the firmware launcher's reader did not. `launcherOutputFindings` now reads them: a program that is there but refused gets **A program the emulator starts cannot be run**, which tells the two usual causes apart by the mark the file has now (no executable mark → reinstall the emulator or run `chmod +x` on it; still marked executable → the card is refusing to run programs from that folder), and a program the kernel would not load gets **The emulator's program cannot run on this device** (built for another processor, or needing a loader this firmware lacks). Only the emulator's own files count: a game the emulator could not read is not called a program, and RetroArch's own `[ERROR] … Permission denied` is left alone. Backend: `player/gamelaunch_firmware.go` (`launcherPermRe`, `launcherExecRe`, `launcherRefusedProgram`, the two findings); `player/game_library_test.go` builds both cases from the lines a shell prints and pins the card's wording, a program that lost its mark against one the card refuses, the exec-format finding (including a program outside the system's folder), and that a game file or RetroArch's own error produces none; `player/gamelaunch_card_test.go` then follows both findings all the way to the launch card through two separate entry points — a library game's diagnosis plus its launcher output, and a start from the Emulators page (`emuTileWatch`) — and reads the card's own body back to check it names them. Not checked: a real emulator folder whose executable marks were dropped, on a handheld — no card was attached here.
- **A game whose engine cannot load its own picture is no longer blamed on the screen.** Reported 2026-12-01 (JH-3FW283): Just Kiss Him Already on a TrimUI Smart Pro (CrossMix) ran for 15.3 s and stopped, and the card said the port's graphics did not start, though the port's log held Ren'Py's own `pygame_sdl2.error.error: Couldn't allocate memory for PNG file or incompatible PNG dll` and `Exception: Could not load image 'gui/window_icon.png'`. The graphics finding matched the word "window" in the picture's name, so the screen was blamed for an image the game's engine could not decode. An image loader failure (`gameDiagPortImageFailRe`: pygame_sdl2/SDL2_image's PNG/JPEG errors, "Could not load image") is now a finding of its own - **Its game engine could not load a picture**, a "likely": the screen did open, and the engine's image library or runtime does not match this device, so the card says to press Update on the port (or reinstall its runtime in PortMaster) and otherwise send the log to PortMaster's Discord (#port-help) - and such a line can no longer produce the graphics finding. Backend: `player/gamediag_port.go`; `player/ports_test.go` builds the case from JH-3FW283's own lines and pins that the image finding replaces the graphics one and shows the engine's error. Not checked: the port on a handheld - no device was attached, and whether the build on that card is the wrong one for the firmware is still the card's own CI to answer.
- **OldBits never plays its intro video on a launch JukaHub makes.** Juka, 2026-12-02: "typically intro plays and then the game launches...we do not need intro and we want to play the game asap". The per-game launchers already set the Hub's own `LB_NO_INTRO=1`, but two launches were left out: opening OldBits Hub itself from JukaHub (to install or remove games) started the Hub without the switch, so its intro video could play; and the Hub's launcher generator was invoked without it. Both now set `LB_NO_INTRO=1` - the Hub's launch through `oldBitsHubLaunchEnv` merged into the port's environment (`data/ports.env` can still override it, as for any port), the generator on its own command line - so every OldBits launch JukaHub makes (the Hub menu, a game's existing Hub launcher, a launcher generated on the spot, and the fallback binary launch) goes straight to the menu or the game. A game whose download did not finish is now refused by name from the Ports panel too, not only from Games → OldBits, so a doomed launch never starts (`startPortScript` in `player/ports.go`). Backend: `player/oldbits_games.go` (`oldBitsHubLaunchEnv`, the generator line in `oldBitsLauncherScript`), `player/ports_env.go` (`portBuildLaunchPlan`); `player/oldbits_games_test.go` pins the Hub's launch environment, that a game launcher does not get it, that an inherited `LB_NO_INTRO=0` is replaced, and the generator's command line. Not checked: a real Hub on a handheld - no card with OldBits Hub was attached here.
- **An OldBits game that failed to start now says so, instead of "It started, then closed itself".** Reported 2026-12-02 (JH-W242BR): OldBits - Futurama on a TrimUI Smart Pro ended after 6.7 s with exit status 1, and the card said the game "was told to stop" and that nothing JukaHub could check was missing - although the port's own log ended with `[launcher] game ended rc=1 after 0s`, OldBits Hub's launcher reporting that the game it started had exited at once with status 1, and `#5532`, the game's own failed-start code. Neither line counted as a cause, so the previous self-end finding (JH-SW7ZNV) fired. A non-zero `[launcher] game ended rc=N after Ns` line is now a finding of its own: the card says the game ended at once with its own error (status N, and its `#<code>` when it printed one) and asks for a reinstall or a report, and the self-end "told to stop" detail no longer appears for it; a status-0 end stays the self-end case, and a bare `#<code>` counts only in an OldBits game launcher's log, so another port's `#` line is not read as one. The same report showed the Ports/OldBits folder holding `.bak` copies of launchers whose games were removed: launchers are written with `AtomicWrite`, which keeps the previous copy, and the stale-launcher pass removed only the `.sh`. Launcher backups carrying JukaHub's own mark are now removed after every sync (a `.bak` of anything else in the folder is left alone). Backend: `player/gamediag_port.go` (`gameDiagPortHubEndRe`, `gameDiagPortOldBitsCodeRe`, the finding in `gameDiagPortLogFindings`), `player/oldbits_games.go` (`oldBitsRemoveLauncherBackups`); `player/ports_test.go` builds the card from JH-W242BR's own lines and pins status 0 and a non-OldBits `#` line, and `player/oldbits_games_test.go` pins the backup cleanup. Not checked: the real Futurama build on a handheld - no game was run here, and what `#5532` itself means is still the game's to say.
- **AndroidRT keeps an app's settings across runs: `SharedPreferences` is a real store now.** Juka, 2026-12-02: "Implement Android better…make sure it runs best…make sure everything works better". `Context.getSharedPreferences(name, mode)` used to resolve to nothing, so a title that read one setting before its first frame got a null class and died on its first call. `player/androidrt/src/jnibase.c` now implements the platform contract: `SharedPreferences` and its `Editor` as real classes, one instance per name for the whole run as Android hands back, the five typed getters and `contains`, `edit()` with `putString`/`putInt`/`putLong`/`putFloat`/`putBoolean`/`remove`/`clear`, `commit()` writing the file before it returns and answering whether it landed, `apply()` merging the values at once and handing the file to one background writer, and `Context.MODE_*`. Values are written to `<data>/shared_prefs/<name>.xml` in Android's own element shapes (`<string>`, `<int value=…/>`, `<long>`, `<float>`, `<boolean>`) through a temp file, `fsync` and rename, so a power cut leaves the previous settings and a second run reads exactly what the first committed. `clear()` drops the puts staged before it, a null `putString` is a remove (as Android's own `commitToMemory` treats a null value), and a commit with nothing staged answers true without rewriting the card. `apply()` no longer writes on the calling thread (unless no writer can be started, or the run is exiting, when it writes there rather than losing the value): the values are in memory (and readable by the next getter) the moment it returns, and the writer's queue is flushed when the runtime exits — `atexit()` for hosts that return from `main`, `apak_prefsFlush()` on the runner's `_exit` path — so a save queued just before a quit still reaches the card. A process killed outright (`SIGKILL`, a crash) loses a write still in the queue, as Android's `apply()` does; `commit()` is the form that waits for the disk. A name that is a path is refused rather than joined into a path (spaces are allowed, as Android allows them); a file over 1 MiB or one that cannot be read is never overwritten and `commit()` answers false. What the runtime cannot honour says so in the log instead of pretending: change listeners are bytecode and never run, `getStringSet` stores nothing and answers the caller's default, and `getAll` has no `java.util.Map` class to return. Tests: `tests/smoke/jniservices_test.c` drives the whole surface through the `JNIEnv` tables — defaults, every type, chaining, one instance per name, `remove`/`clear`, the escaped UTF-8 string, the refused path-looking name, the file's own element shapes, `apply()` being readable the moment it returns, and a `commit()` after an `apply()` keeping both writes — and `run-smoke.sh` runs the same binary a second time with `--prefs-reload`, so persistence across processes is a check rather than a claim, including the write that was still queued on a second file when the first process exited. The services test reports 90 checks in its first phase (89 on the Windows subset), 59 after the restart, and 51 in a flush-mode run, 3 of them the new flush checks, which drives `apak_prefsFlush()` itself (the function the runner calls before `_exit`) and proves the inline fallback an apply() takes with the writer stopped; proving the two new paths, taking `commit()`'s snapshot before it merged failed the first phase's `commit() wrote the newer map: neither the applied nor the committed key is lost` check, and making the writer drop its queue with the exit flush disabled failed `an apply() still queued at process exit was flushed to the card — missing` in the reload phase. Not checked: a real APK on a Smart Pro reading its own preferences — no handheld is attached here.
- **Notifications and trophies now play the sounds you chose, not just the built-in ones.** Juka, 2026-12-01: "add ability to customize notification sound...and maybe trophy sound too...". The app's sound family (`player/soundpack.go`: Chime, Confirm, Cancel, Trophy, Alarm, each with a quieter "-soft" twin) could be played by name from code but never chosen by the owner; JukaHub now stores the choice (`notifSound`, `trophySound`) in the user config, shows it in Settings → Sound & haptics as "Notification sound" and "Trophy sound" choice rows, and honours it: a notification toast raises the chosen sound instead of the hard-wired error/success tock, and the trophy chime plays the chosen sound instead of the tier chime. The by-event answer — the error tock for errors/warnings, the success tock for success/scene-switch toasts, the tier chime for trophies — stays the default when nothing is stored, and an unknown name falls back to it. Backend: `notifSoundIn/Set/Score`, `trophySoundIn/Set/Score`, `notifPlayFeedback`, `bootSfxPlayPcm` and `bootSfxPlayScore` in `player/sound.go`, the two rows in `player/setmodel.go`, the branch in `trophyPlayChime` (`player/trophy_sound.go`); `player/soundpack_test.go` covers the resolution. Not checked: playing a chosen sound on a real device.
- **A port that ran and then closed itself says so, instead of "JukaHub found nothing missing".** Reported 2026-12-01 (JH-SW7ZNV): Celeste Classic on a TrimUI Smart Pro quit after 4.1 s with exit status 0. Its log ended after `now loading...`, `ready`, `sdl reports 1 controllers` and `picked controller: 'Xbox 360 Controller'`, then the port's own cleanup (`Killed $GPTOKEYB`, `systemctl: command not found`), and the card said only that nothing JukaHub can check was missing — an answer about files, not about why the game stopped. A port that ends by itself within eight seconds always opens the card (`gamediag.go`); when its output names no cause, a finding already exists, and JukaHub did not stop it, the card now titles the port **stopped** (it ran, so "didn't start" was wrong) and adds **It started, then closed itself** (a "may be"): the game was told to stop rather than failing to start — its own Exit control (Start + Select in many ports; some games also quit on the pad's Guide or Menu button) or a stop signal from outside JukaHub — and tells the owner to send the log to PortMaster's Discord (#port-help) if they pressed nothing. It is added only when the log holds a line of the port's own, so a silent port keeps the old honest "found nothing" instead of a claim that its game ran. Backend: `gameDiagPortSelfEndIssue` / `gameDiagPortOwnLine` (`player/gamediag_port.go`), called from `exited` (`player/gamediag.go`); `player/ports_test.go` builds the case from JH-SW7ZNV's own lines and pins the runs that must stay silent (JukaHub stopped it, it ran past the window, its output names a cause, a finding is already there, only the shell's noise). Not checked: whether this ccleste run was closed by its Guide/Menu button or by a signal — the log is the same either way, and no handheld is attached here.
- **OldBits games are started by the Hub's own launcher, including the ones JukaHub installed itself.** Reported 2026-12-01 twice (JH-CAJMS4: "OldBits - Futurama didn't start… exit status 2" after 1.3s with an empty log; JH-EPWS95: "exit status 1" after 1s with only `#5532` in the port log), while JukaHub's card said nothing it could check was missing. The launcher JukaHub wrote was `cd <game folder>; exec <binary>` — but an OldBits game is not a bare binary. Its pack ships `oldbits.json` (`binary`, `with_disc`, `disc_file`), `oldbits.env`/`.default`, and the Hub writes a per-game `<games>/<Name>.sh` that sources those options, checks the launch ticket, passes the required `./disc` argument and sets `LB_GPU=gles LB_RENDER_THREAD=1`; without the argument the game exits 2 silently. JukaHub now uses that Hub launcher when it exists (and appends the last 40 lines of the game's own `log.txt` to JukaHub's launch log, so a later failure is no longer "nothing to check"). A game without the Hub's launcher now asks the Hub itself for the file: the Hub ships its generator in `assets/r36_launcher.bash`, and running it with `LB_ROOT=<games>` writes exactly the launcher its menu would (ticket, intro, governors, `log.txt`), which JukaHub then runs under the Hub's own environment (`LBHUB_ROOT`, `LBHUB_MENU`, `LB_HUBD`) and with `LBHUB_WRAP=1`, the Hub's marker that this is not a menu launch, so the launcher records no second `from=menu` session. Only when the generator is absent or writes nothing does the built-in fallback run: it sources `oldbits.env` and the unset defaults, asks the installed `lbhub --sx-run` to prepare the launch, exports the renderer variables and `LB_STALL_DUMP=1`, passes `./disc`, writes the game's own output to `log.txt` and appends its last 40 lines to JukaHub's launch log. A device rerun (JH-KA6VRR) after the first half landed showed the difference: the old direct exec ended with status 2 and no argument, while the rebuilt launcher reached the game and it ended with status 1. JH-EPWS95 then identified `#5532`: it is not shell output but the game's own fatal-error code — the ARM64 Futurama binary formats `#%u` to stderr on a failed start (the same convention the Hub's launcher documents as `#7915` for LD_PRELOAD) — so the prep had run and the game had opened its disc. Two guesses the real launcher and the game's syscalls disproved are gone: the `disc` symlink (the game takes `./disc` as a prefix and opens `disc.obo`/`disc.obd` beside it, as `newfstatat` shows) and `LBHUB_WRAP` before `--sx-run` (the `lbhub` binary carries no such name; only the shell template reads it, to skip the session record). An unfinished download is refused by name before launch: the manifest's `disc_file` must exist at its `disc_size`, otherwise the card says "<name> cannot start: disc.obd is missing/incomplete. Open OldBits Hub and finish downloading it". Artwork now comes from the game's catalogue id (`oldbits.json`): a picture in the game folder, then the installed Hub's `assets/covers/<id>.png`, then the catalogue poster `https://oldbits.net/media/covers/<id>_lb.jpg` fetched in the background and written as the library PNG (one fetch per game, a 10-minute miss cache). That matters because the game pack carries no picture and the Hub bundles only 19 covers, so Futurama had none. Backend: `player/oldbits_games.go`, `player/ports_library.go`; `oldbits_games_test.go` adds the manifest-binary, Hub-launcher hand-off, Hub-generator, missing/partial disc, launch-refusal, local Hub cover, catalogue URL and real JPEG-download cases. Not checked: a real OldBits game started on a handheld, the downloaded cover not viewed on a device, and what the game's `#5532` itself means — the Hub's own launcher now keeps the game's output in `log.txt`, so the next report carries it; the PC here cannot run the ARM binaries (they were run under qemu only to see which files the game opens, which is how the `disc.obo`/`disc.obd` pair and the stderr `#<code>` were found).
- **SDL 1.2 games now reach `SDL_main` instead of being refused as broken SDL2.** Juka, 2026-12-01: the non-device half of the AndroidRT plan. Scanning real APKs found Meritous (`tmp/apkstore-trial/net.asceai.meritous_4.apk`): its manifest activity `net.asceai.meritous.MainActivity` is Java-only, `lib/arm64-v8a/libapplication.so` exports `SDL_main`, and its bundled `libsdl_main.so` exports SDL 1.2's `Java_org_libsdl_app_SDLActivity_nativeInit` but not SDL2's `nativeSetupJNI`. The runner saw `SDL_main`, classified the APK as SDL2 and refused it with `does not export nativeSetupJNI` before `SDL_main`. `src/sdlrun.c` now has `runSdl1Activity()`: it plays the same Java `SDLActivity` side (class, Surface, window, input queue, thread, loop) but calls `nativeInit(String)` instead of `nativeSetupJNI`/`nativeRunMain`, skips the SDL2-only audio/controller/HID/surface callbacks, and answers the methods SDL 1.2's Java glue asks for (`getFilesDir`, `getExternalFilesDir`, `getLocale`, `getCurrentOrientation`, `vibrate`). `src/runner.c` decides from the libraries: `nativeInit` present and `nativeSetupJNI` absent means SDL 1.2; it then loads the separate `libsdl_main.so` and runs its `JNI_OnLoad` before `nativeInit`, because the real game library does not link the glue (the glue links the game library) and Java's `System.loadLibrary` is what normally loads it. A library with neither still refuses by name. Host proof: `tests/smoke/sdl1app_test.c` drives the real driver with `fake_sdl1app.c` and a fake `libsdl_main.so` (`fake_sdl1_native.c`); `run-smoke.sh` also drives the real Meritous manifest/DEX through the runner with fake x86_64 natives, a broken-library refusal (exit 3, `does not export nativeSetupJNI`), and an SDL2 regression. That is **19 new assertions** (7 driver, including two that pin `nativeInit` returning before `SDL_main` and the Java-side loop staying alive; 6 runner positive, including the separate `libsdl_main.so` load; 3 refusal; 3 SDL2 regression); the final Ubuntu 24.04 suite is **452 passed, 0 failed, 0 skipped** (Vulkan section still 117). Not checked: the real `arm64-v8a` Meritous GLES1 render, input or audio — this host has no `libGLESv1_CM` and no arm64 execution, so the tests prove the Java entry, classification and cross-library `nativeInit` → `SDL_main` path, not a frame on the Smart Pro; B1/B3/B4 remain device-blocked.
- **A TrimUI icon set now works from the stock `Emus/_theme` folder, and a flat `ic-*.png` set resolves console by console.** Juka, 2026-12-01: "Use emulator icons https://github.com/nco-design/TSPS-emu-set-flat". That set is made for the stock launcher: its README says to paste the pictures into `<SD>/Emus/_theme`, a folder JukaHub never read — its own packs live in `<SD>/Icons/<pack>/`, so the set's own install instructions left JukaHub still drawing vector glyphs. `Emus/_theme` (on the card, then in the firmware tree) is now listed as a pack of its own, **TrimUI theme (Emus/_theme)**, with a folder of that name inside `Icons` taking precedence: `iconPackFolderDir` resolves the one pack that lives outside `Icons`, and `iconPackScan`/`iconPackSync` read it through that. The set's naming had to be understood as well. `ic-gba.png` splits on its hyphen and already matched GBA, but its `bg-*.png` background sheets were read as icon candidates too, so a whole background could be decoded and drawn as a tile's picture wherever it outranked that console's `ic-` twin — `iconPackBackdrop` now skips them. Three names had no glyph: **PICO-8** (`ic-pico8.png`) now draws the cartridge glyph the other homebrew engines (TIC-80, EasyRPG, OpenBOR) draw, and a pack may supply that glyph at all — `iconPackTakesGlyph` admits `rom` where only `emu-*` was drawn before, in `iconPackRead` and `iconPackDraw` — with `iconPackPreferred` deciding PICO-8 speaks for it; **PGM** (`ic-pgm.png`) is an arcade board and maps to the arcade glyph beside CPS1-3, Naomi and Atomiswave. Game & Watch (`ic-gw.png`) and WonderSwan (`ic-wsc.png`) have no glyph in `icondefs.go`, so their pictures stay unused rather than being given another console's tile: a pack picture stands in for a console's own glyph, it does not create one. Backend: `player/iconpacks.go`, `player/iconpacks_draw.go`, `player/iconemu.go`; new `player/iconpacks_test.go` builds the set's real file list and asserts the glyph each console gets, that `ic-md` wins over `bg-md`, that the theme folder is listed once with an `Icons` copy winning, and that the cartridge glyph is the only non-`emu-` one taken. Not checked: the set on a handheld — no picture from it was looked at on a screen. Nothing from the set is bundled: the repository carries no licence for its art, so JukaHub reads the copy on the card.

### Changed

- **SmartTube is recognised by name: the store says why an Android TV app cannot run and where YouTube does.** Juka, 2026-12-03: "make sure android apks launch like smart tube". SmartTube is an Android TV app — a Kotlin/Java TV interface (Leanback and the View framework) over ExoPlayer and Android's MediaCodec decoder — so AndroidRT has neither a View layer to draw it nor a hardware video decoder to play with, and its libraries carry no NativeActivity or GameActivity entry to start. It used to get the generic "Java startup only — no screen yet" answer with no route at all. `apkStoreVerdict` now knows SmartTube's packages (F-Droid's `app.smarttube.fdroid`, the GitHub stable and beta ids, and the older SmartTubeNext one): a Java-tier APK with one of them keeps the same tier and pill, but the explanation names SmartTube, says what is missing and ends with the route that works — **Media** (Start → Media, whose For you, Trending and Shorts tabs and search box are JukaHub's own yt-dlp player, which a youtube.com link from the Browser also opens) — plus the firmware that runs the app itself (gammaOS Core on a Smart Pro, gammaOS Nano on a Brick, or the Android Translation Layer on a Linux machine with Wayland or X11). The Store catalogue carries the same entry, so SmartTube is explained before an APK is even copied in. **Play now says this before it starts**: an APK on the Java tier opens "No screen for <app> yet" with the store's own explanation and the route, and a **Start it anyway** button that runs the startup as before — nothing is claimed or staged until that press (`apkStoreLaunchNotice`, `apkStorePlayAnyway`, `player/apkstore.go`). **The route was wrong and is now built from the menu**: there is no \"YouTube\" chip on the Media screen, so the words are composed from the tabs `mediaTabLabel` really draws (`For you`, `Trending`, `Shorts`) and name the Start → Media path. Backend: `player/apkstore_verdict.go` (`apkStoreKnownTVApps`, `apkStoreYouTubeRoute`, the package passed in from `player/apkstore_scan.go`), the catalogue (`player/apkstore_catalog.json`, `apk-catalog.json`), and the docs (`docs/ANDROID.md`, `docs/MOVIES_TV.md`). Evidence, not string assertions: `player/apkstore_smarttube_test.go` builds a real APK archive whose `AndroidManifest.xml` is binary XML with `app.smarttube.fdroid`, puts its folder on the store's own root list (`JUKAHUB_APK_DIRS` → `apkStoreScanRoots`) and drives `apkStoreScan` → verdict → `apkStoreRowPill`/`apkStoreRowSubtitle` → `apkStoreDetailsText` → `apkStorePlay` (asserting the sheet's exact title, body and buttons); the route test pins every tab label it names and that no YouTube chip exists; and the same file scans, profiles and launches the repository's real native fixture APK through AndroidRT's loader, asserting the child's own output and a clean exit. The whole player package suite, `go vet` and `gofmt` pass. **Not proven:** SmartTube itself still cannot run — the SmartTube APK is a fixture, not the published app, no real SmartTube APK was on this machine, and nothing here adds a View layer or a hardware decoder; the route text and the launch notice are proven, a SmartTube launch is not.
- **Voice rooms answer much faster and stay smooth, and the Voice page shows your microphone working.** Juka, 2026-12-01: "improve voice chat on mumble...it seems to work but slow..Make it seamless...Make sure MIC is working". The delay had piled up at every step: the microphone handed its sound over in 64 ms chunks and was read once per screen frame (66 ms apart at the handheld's idle 15 fps); the writer sent on a 20 ms timer; every packet went through the TLS connection, where one packet lost on Wi-Fi holds back all the others; playback kept no lead on the device (gaps) yet never shrank its queue after a burst, so one hiccup left the rest of the sentence up to 360 ms behind; and gopus's default 64 kbit/s plus headers is over Murmur's default 72 kbit/s limit per person, past which the server drops packets. Now a call reads the microphone on its own goroutine every 10 ms from a 16 ms device buffer (`micOpenLive`; arecord gets 20 ms periods) and sends each frame at once, by UDP like Mumble's own apps (`chatvoice_mumble_udp.go`: OCB2-AES128 keyed by the server's CryptSetup, a ping every second, back to the TLS connection — with a tunnelled ping telling the server — when UDP goes unanswered). Each speaker gets an adaptive jitter buffer (40 ms in reserve, grown only when it ran dry, backlogs dropped) fed at the sound card's pace 40 ms ahead, and a lost UDP packet is filled by Opus concealment. Opus runs at 24 kbit/s, under the server's `max_bandwidth`, with complexity 5 on ARM. The microphone gets a DC blocker and an automatic gain that holds still while others' voices play, two more tries before "Listening only", and the Voice page a microphone card (device, level meter, a warning when it gives no sound) and the round trip in the header. The log names the voice path and the encoding/decoding time per frame. Static checks only; not yet run on a handheld.
- **Smart Pro S: the vibration motor stops again — the real cause of "the whole device vibrating like crazy" when JukaHub opens.** Follow-up to the 2026-12-01 TG5050 report below (JukaHub-Trimui.zip on JukaMixOS: fan "incredibly fast", device shaking from launch). The morning fix only stopped GPIO 236 being exported on an *unidentified* board; on a board correctly identified as a Smart Pro S the motor was still driven the TG5040 way. On the TG5050 `/sys/class/motor/level` is not a strength preset beside a switch: it is the motor (any non-zero value spins it, 0 stops it — what spruceOS's RetroArch rumble writes). `haptics.go` wrote the pulse strength there, toggled GPIO 236 as the "switch" and never put level back to 0, so the first UI beep at startup left the motor spinning flat out until something else wrote the node; a coin motor running continuously also sounds like a fan at full tilt. Now the TG5050 layout exports no GPIO at all: a pulse writes the strength to level (at least 30% of its range, so a Soft tick still starts the motor) and the timer, `stop()` and a new exit hook (`hapticsRelease`) write 0 back; detection writes 0 first, which also stops a motor an older build left running, and a node that refuses that 0 opens no motor. Where the driver also has `/sys/class/motor/enable`, both are switched on and both are zeroed on off. The stream helpers (`player/native/stream_sys.c`, used by PS Remote Play and Moonlight) had the same layout and the same bug: their probe no longer exports GPIO 236, a `motor_level` ending in `/motor/level` is treated as the motor (zeroed on every off, at open and by the crash guard), and JukaHub hands a level-only motor over as `motor_gpio` = `motor_level`. **Fan:** Auto's own curve (used when no fan owner is found) and Quiet now stay under the firmware's `user_max_state` — TrimUI's fan setting — instead of raising it to `max_state` before every write; only Max and the 85 °C emergency lift it, and after an emergency the cap the fan had when JukaHub took it still bounds the curve. Tests: `player/haptics_export_test.go` rewritten (level zeroed at detection/after a pulse/at stop/at exit, nothing exported on a TG5050 or an unknown board, enable+level both off, TG5040 still exports 227, the 30% floor), `fan_off_test.go` `TestFanCurveStaysUnderTheFirmwareCap`; native host tests 239/239 in `test_stream_sys` (new TG5050 level, enable, hand-over and crash-guard cases) with ASan/UBSan, whole `run-host-tests.sh` green. Static checks only (twostep, alignchk, typelite, initcycle); not yet run on a handheld — the level-node semantics come from spruceOS's Smart Pro S RetroArch integration, not from a TG5050 here.
- **The speed profile is now a complete, test-enforced mapping of every core the app supports, and MAME 2000 was the last one without a trade.** Juka, 2026-12-01: "improve all emulators". The list is the app's own core catalogue — `emuCoreSystems` in `player/emusystems.go`, the table the Emulators and Core builds pages read — 78 rows that expand to **97 concrete core stems** (`emuSpeedCoreAliases` in the new `player/emuspeed_coverage.go` expands the family prefixes: `mame` to the eight MAME builds, `beetle_saturn` to Beetle Saturn and Mednafen Saturn, `desmume` to DeSmuME and its 2015 fork, and so on). Each stem is now in exactly one of two states: a speed table in `player/emuspeed.go` (39 of the 97) or a written reason in `emuSpeedExamined` (58) saying what was checked and why no level changes it. **The one real gap found was MAME 2000** (`libretro/mame2000-libretro`, `src/libretro/libretro_core_options.h`): `mame2000-frameskip` takes `disabled|auto|threshold`, defaults to `disabled`, and its own text is "Skip rendering frames to keep the audio output in sync when the host cannot run the game at full speed. 'auto' uses the frontend's audio-buffer hint" — **Fast** now writes `auto`, the same audio-buffer-driven trade MAME 2003 and 2003-Plus take, and its options folder (`MAME 2000`) was added. The two cores the catalogue names under their pre-2021 spellings share their successors' tables through `emuSpeedCoreFamilies` (`reicast` → Flycast, `beetle_saturn` → Mednafen Saturn), so an old build gets the same trade as the new one. The 58 reasons group as: the 8/16-bit and handheld cores Automatic already leaves at their own settings and whose own option tables register no filter, resampler or upscale to turn off (FCEUmm, Stella/Stella 2014, ProSystem, vecx, the Lynx, Neo Geo Pocket and WonderSwan cores, Virtual Boy, Pokémon Mini, Gearboy, TGB Dual, VBA-M, Meteor, SMS Plus, Gearsystem, Blastem, bsnes, QuickNES, Mesen, Mesen-S, Beetle PCE and Mednafen PCE); the emulators that are not RetroArch launches (DuckStation, PCSX2, Play!, lrps2, Citra, and Dolphin, whose speed is `dolphin_speed.go`'s); and the cores whose only lever would be a correctness one (current MAME's and MAME 2015/2016's throttle, DOSBox-pure's CPU cycles, NeoCD's CD speed), plus ParaLLEl N64 (no frameskip; its graphics trade is `n64light.go`'s) and FB Alpha 2012 (only the loaded game's DIP switches). Backend: `player/emuspeed.go` (the MAME 2000 table and the two families), new `player/emuspeed_coverage.go` (aliases, reasons, catalogue expansion), new `player/emuspeed_coverage_test.go` and a new `TestMAME2000FastTakesItsOwnAutoFrameskip` in `player/emuspeed_arcade_amiga_test.go`. Before the change the tests failed with 60 unexamined stems and MAME 2000 writing nothing; after it they pass, and the coverage test enforces the invariant from here on: a core added to `emuCoreSystems` without a table or a reason fails it, as does a placeholder reason or a reason naming a core the catalogue no longer has. Not checked: any of these games on a handheld — no frame rate was measured.
- **A Smart Pro S on an unfamiliar CFW keeps its fan, and GPIO 236 is no longer exported on a guess.** Reported 2026-12-01 from a TG5050 running JukaMixOS with `JukaHub-Trimui.zip`: the moment the app opened, "the fan seems to spin incredibly fast, and the whole device begins vibrating like crazy" — absent under CrossMixOS and JukaMixOS alone. Two TG5050-only paths could do that, and both were guesses the firmware never makes. **The fan:** Auto leaves the fan alone only when JukaHub recognises its owner, and the check was a fixed list of process names (`hardwareservice`, `adaptive_fan`, `thermal-watchdog`, …) plus a kernel thermal-zone binding; a CFW whose fan script is called something else looked like nobody, so JukaHub took the fan and ran its own curve — whose quietest spinning step is 20/31 of the PWM range and which raises `user_max_state` to `max_state` before every write, louder than the firmware ever runs it. The check now falls back to name fragments (`fan`, `thermal`, `therm`, `cooling`, `cooler`, `hwmon`) in argv[0] or argv[1], so a running thermal service JukaHub has never been told about still counts as the owner. New **Settings → Fan → Off (firmware)** (`fanMode` `"off"`, also stored from `"firmware"`/`"leave"`/`"none"`): JukaHub reads the fan and writes neither `cur_state` nor `user_max_state` — not the curve, not the 85 °C emergency, not a hand-back, because a hand-back is a write too; a fan it had taken is left at its last level. The row's detail names the owner it found, or says nothing else was driving it, and the note says to use Off only where something else does. **The motor:** `haptics.go` exported GPIO 236 itself whenever `/sys/class/motor/level` was there without `/sys/class/motor/enable`, and every pulse then toggled that pin; the export now goes through `motorGPIOExportAllowed`, so 236 is driven only on a board identified as a Smart Pro S and a board that cannot be named gets no vibration instead of a guess (GPIO 227, the TG5040 pin, is unchanged). Both refusals are logged (`haptic: … the level node … is there; vibration stays off`) and recorded for the report. **The Device check** now prints, in every saved report, the fan (`pwm-fan` node, `max_state`/`cur_state`/`user_max_state`, and whether the firmware, JukaHub or nothing was driving it) and the motor (the level node, the driver's own switch or the exported pin, the strength range, and whether JukaHub drives it), so the next TG5050 report settles this from the hardware log rather than from a description. Tests: `player/fan_off_test.go` (Off writes nothing at 90 °C with the fan marked as JukaHub's, no hand-back, the stored spellings, the report's owner line) and `player/haptics_export_test.go` (236 refused on an unidentified board with nothing exported, exported on a TG5050, the driver's switch preferred, 227 unchanged). Not checked on a handheld — no TG5050 is attached here — so which of the two was making the noise is still the first question the new report lines answer.
- **MAME 2010, the Amiga core and the Faust SNES core each had a default drawing work no one needed, and six more cores were examined and found clean.** Juka, 2026-12-01: "improve all emulators", the pass that closes the speed profile over the arcade and computer cores. **MAME 2010** (`libretro/mame2010-libretro`, `src/osd/retro/retromain.c`, `retro_set_environment`'s `vars[]`) registers `{ "mame_current_frame_skip", "Set frameskip; 0|1|2|3|4|5|6|7|8|9|10" }`, and a variable's first value is the frontend's default — so the core drew every frame, `check_variables()` reading the value with `atoi()` into `set_frame_skip` and calling `video_set_frameskip()`. **Fastest** now writes `1`: one frame in two is not drawn. (Its neighbouring "Enable multithreading (Restart)" is deliberately not written — the core claims nothing about it being faster, unlike PCSX-ReARMed's GPU thread.) **Amiga** (`libretro/libretro-uae`, `libretro/libretro-core.c`, `option_defs_us`): `puae_gfx_framerate` ("Video > Frameskip", "Not compatible with 'Cycle-exact'.") takes `disabled|1|2` and defaults to `disabled`, so **Fastest** writes `1`. **SNES, the Faust PPU (SupaFaust)** (`libretro/supafaust`, `libretro.cpp`, `options[]`): `supafaust_h_filter` ("Horizontal blend/double filter; phr256blend_auto512|phr256blend_512|512_blend|512|phr256blend") defaults to `phr256blend_auto512`, and `pipe_option()` passes that string straight to Mednafen's `snes_faust.h_filter`, so every frame's 256-wide picture is blended up to 512 — **Fastest** writes `512`, the core's own unfiltered output (sharper, more aliased). **Six cores examined and found with nothing left to win**: MAME 2015 (`src/osd/retro/libretro.c`) and MAME 2016 (`src/osd/retro/libretro.cpp`) register no frameskip at all (read_config, auto_save, throttle, cheats, nag, renderer, osd, cli; 2016's "Main CPU Overclock" defaults to `default`); FB Alpha 2012 (`svn-current/trunk/src/burner/libretro/libretro.cpp`) registers only the game's DIP switches; SwanStation (`src/libretro/libretro_core_options.h`) already runs `ResolutionScale` `1`, `TextureFilter` `Nearest`, PGXP off, `WidescreenHack` off and its software renderer's `UseThread` `true`; Beetle PCE (`libretro/beetle-pce-libretro`, `libretro_core_options.h`) has no frameskip key and already defaults `hires_blend` `disabled`, palette `RGB`, resampler quality `0` and overclock `1`; blueMSX (`libretro/blueMSX-libretro`, `libretro_core_options.h`) has no frameskip key and already VDP sync `Auto` and No Sprite Limit `OFF`. Rules kept: written only where the options file holds nothing or the core's own default, a player's value is kept and logged as theirs, and every write goes through `raScopeApply`'s journal, which puts the previous value back when RetroArch exits, including after a crash. Backend: `player/emuspeed.go`, with the three new folders (`MAME 2010`, `PUAE`, `Beetle Supafaust`) added to `emuSpeedCoreConfigFolders`; new `player/emuspeed_arcade_amiga_test.go` proves each trade, each kept player value, the Fast/own silence and the six no-table cores — and fails against the old table (checked: six assertions fail with the entries removed), then passes. Not checked: any of these games on a handheld — no frame rate was measured.
- **The last nine cores without a speed entry were examined against their own sources, and five of them had a default costing real per-frame work.** Juka, 2026-12-01: "improve all emulators". Nothing in the lineup is now unexamined. **Gambatte** (`libretro/gambatte-libretro`, `libgambatte/libretro/libretro_core_options.h`): `gambatte_audio_resampler` defaults to `sinc` ("'Sinc' produces the highest quality. 'Cosine' improves performance on low-end hardware") and `gambatte_gbc_color_correction_mode` to `accurate` ("'Fast' merely darkens colors and reduces saturation, and may be used on low-end hardware if the 'Accurate' method is too slow") — **Fastest** now writes `cc` and `fast`. **SameBoy** (`libretro/SameBoy`, `libretro/libretro.c`, `vars_single[]`): colour correction defaults to `emulate hardware` and the high-pass filter to `accurate`, so **Fastest** writes `off` for both. **VBA Next** (`libretro/vba-next`, `libretro/libretro_core_options.h`): `vbanext_frameskip` (under `#ifdef USE_FRAME_SKIP`) defaults to `0`, so **Fastest** writes `1` and draws every other frame; a build without the flag has no such key and is left alone. **Beetle Saturn** (`libretro/beetle-saturn-libretro`, `libretro_core_options.h`): `beetle_saturn_sh2_interleave` defaults to `exact`, and the core documents its own Fast mode — "measured gain about 15% on Daytona USA and Virtua Fighter 2", `8` labelled "Fast (8 cycles, recommended)" — so **Fastest** writes `8`; a game that hangs or desyncs wants `Exact` back. **Kronos** (`libretro/yabause`, branch kronos, `yabause/src/libretro/libretro_core_options.h`): every default is already the cheap one except `kronos_skipframe` `0`, so **Fastest** writes `1`. **Stella/Stella 2014**, **ProSystem**, **vecx** and **Beetle Lynx** were examined and need nothing: `stella2014_color_depth`/`prosystem_color_depth` `16bit`, both low-pass filters and `stella2014_mix_frames` `disabled`, `vecx_use_hw` `Software` with `vecx_res_multi` `1` and `vecx_bloom_brightness` `0`, `lynx_pix_format` `16` with `lynx_force_60hz` `disabled`. A value you chose yourself still stays and is logged as yours, a file already at the cheap value is left alone, and every write goes through `raScopeApply`'s journal, which puts the previous value back when RetroArch exits, including after a crash. Backend: `player/emuspeed.go` plus the five core folders in `emuSpeedCoreConfigFolders`; new `player/emuspeed_light_test.go` proves each trade, each kept player value, the Fast/own silence and the four no-table cores — and fails against the old table (checked: nine assertions fail with the entries removed), then passes. Not checked: any of these games on a handheld — no frame rate was measured.
- **The NES's Nestopia core was running a full NTSC-composite filter over every frame with no speed level able to turn it off.** Juka, 2026-12-01: "improve all emulators", the first core added to the speed profile since the audit closed. Nestopia's own table (`libretro/nestopia`, `libretro/libretro_core_options.h`) registers `nestopia_blargg_ntsc_filter` with the default **`composite`** — not `disabled` — so every frame is modulated into a composite signal and upscaled with its bleed, dot crawl and softness; that is a per-frame pass on a chip this weak, and it was on while the speed levels had nothing to say for the NES. **Fastest** now writes `disabled` (the core's own other value): the picture becomes the raw 256x240 output, without the CRT look. A filter you chose yourself — `svideo`, `rgb`, `monochrome` — is kept and logged as yours, and a file already at `disabled` is left alone. FCEUmm was checked in the same source and has nothing left: `fceumm_sndquality` already defaults to `Low` (the value its text contrasts with "increases performance requirements") and `fceumm_ntsc_filter` to `disabled`. Backend: `player/emuspeed.go`; new `player/emuspeed_nes_test.go` asserts the emitted text, that a player's own filter survives and is reported as theirs, that Fast and "Emulators' own" write nothing, and that FCEUmm has no table — and fails against the old table (checked: four assertions fail with the entry removed), then passes. The values go through `raScopeApply`, so the journal puts `nestopia_blargg_ntsc_filter` back when RetroArch exits, including after a crash (`player/emuspeed_restore_test.go` covers that path for the table's keys). Not checked: a NES game on a handheld — no frame rate was measured.
- **YabaSanshiro's auto-frameskip default was wrong in our table, and the 3DO's CEL engine now draws each list in one go.** Juka, 2026-12-01: "improving emulator as much as possible", closing the two entries the speed-profile audit had rested on a third party's option listing. **Saturn (YabaSanshiro)**: the core registers `{ "yabasanshiro_frameskip", "Auto-frameskip; enabled|disabled" }` in the `yabasanshiro` branch of `libretro/yabause` (`yabause/src/libretro/libretro.c`), and the first value of a variable is the frontend's default — so auto-frameskip is **on out of the box** and `enabled`, not `disabled`, is the core's default. Our `Defaults` list said `disabled`, which meant we wrote `enabled` back over a player who had turned auto-frameskip off and never logged it as theirs. It now lists `enabled`: the level's write is the no-op the core already does, and a player's own `disabled` stays and is logged as yours. **3DO (Opera)**: `opera_dsp_threaded` is a real key, not a leftover — `libretro/opera-libretro`'s `libretro_core_options.c` registers "Threaded DSP" (values `disabled|enabled`) under `#if defined(THREADED_DSP) && defined(HAVE_THREADS)`, and `opera_lr_opts.c` polls `dsp_threaded` on every load into `opera_lr_dsp_init()`, so it stays. The same source has the frame-rate lever the levels never took: `opera_cel_speed` (CEL Engine Speed, `1x|1.5x|2x|3x|4x|unlimited`, default `1x`), whose own description is "Above 1x is not accurate but can raise frame rates in drawing-bound games. 'Unlimited' draws each CEL list instantly, as cores before October 2026 did" — **Fastest** now writes `unlimited`, so a sprite list is drawn in one go instead of being paced against the emulated clock every frame (a game that paces sprites for timing loses that pacing). Rules kept: written only where the file holds nothing or the core's own default, a player's value is kept and logged as theirs, and these levels have no retry of their own — their settings go through `raScopeApply`, which restores the files when RetroArch exits, including after a crash. Backend: `player/emuspeed.go`; new `player/emuspeed_saturn3do_test.go` asserts the emitted CEL speed and DSP thread, that a player's own `disabled` frameskip and `2x` CEL speed survive and are reported as theirs, and that Fast and "Emulators' own" write none of it — and fails against the old table (checked: three assertions fail with the old values restored), then passes. The restore is journalled per edit, so a new key or a changed default comes back without touching the restore code: `raScopePlanFormat` records `{key, had, before, wrote}` for every value before writing (`racfgscope.go`) and `raScopeRestoreLocked` puts each record back on RetroArch's exit, on the failsafe and at the next start — new `player/emuspeed_restore_test.go` applies the real levels to a real options file and requires the exact pre-launch bytes for `yabasanshiro_frameskip`, `opera_dsp_threaded` and `opera_cel_speed`, and requires no journal at all when a level changes nothing. Not checked: a Saturn or 3DO game on a handheld — no frame rate was measured.
- **The SNES cores were writing frameskip keys they do not have, and two of them now drop a per-frame blend instead.** Juka, 2026-12-01: "improving emulator as much as possible", the pass that closes the speed-profile audit. Mainline Snes9x registers **no frameskip option at all** (its list is region, aspect, overscan, hires, hires blending, audio interpolation, Blargg, the five layers, clip windows, `snes9x_gfx_transp`, the sound channels, the lightgun crosshairs, invalid VRAM access and the echo hack), so its `snes9x_frameskip = "auto"` line was one the core never read; Snes9x 2010 and Snes9x 2005 name theirs **`snes9x_2010_frameskip`** and **`snes9x_2005_frameskip`** (`libretro/snes9x2010` and `libretro/snes9x2005` `libretro_core_options.h`), so `snes9x2010_frameskip` and `snes9x2005_frameskip` were dead keys and those two cores never skipped a frame either — both now write the real names (Snes9x 2002 keeps the bare `snes9x2002_frameskip`, which its own header confirms). What the SNES cores do have is a picture trade the levels never took: **Fastest** now writes `snes9x_gfx_transp = "disabled"` (mainline: the colour-math pass of every frame skipped, so a waterfall, a shadow or a faded sprite loses its transparency) and `snes9x2002_transparency = "disabled"` (Snes9x 2002's own words: "Disable to improve frame rate at the expense of rendering accuracy"). Every other core the levels touch was audited against its published option table and had **nothing left to win**: Genesis Plus GX, PicoDrive, Beetle PCE Fast, gpSP and mGBA all take `disabled|auto|…` and are already at `auto`; Handy's `handy_frameskip` is already `Auto`; FBNeo's `fbneo-frameskip-type` already `Auto`; MAME 2003's and MAME 2003-Plus's `frameskip` take `auto` (2003-Plus's `auto_aggressive`/`auto_max` only skip on a lower threshold); DeSmuME and DeSmuME 2015 already run the JIT with frameskip 1 at 1x; melonDS's `melonds_threaded_renderer` is already `enabled` and it has no frameskip; Yabause's `yabause_frameskip` is `disabled|enabled`; YabaSanshiro's auto frameskip is **on by default**; Virtual Jaguar's `virtualjaguar_usefastblitter` became `Accurate|Fast` in v2.3.2 with its stored values left alone, so `enabled` is still the fast blitter the level writes; Opera's current option list has no `opera_dsp_threaded` — that key stays for older 4DO-based builds and does nothing now. Every value is written only where the file holds nothing or the core's own default; a value you chose is kept and logged as yours; the levels touched have no crash-retry path of their own — their settings go through `raScopeApply`, which puts the files back when RetroArch exits, including after a crash. Backend: `player/emuspeed.go`; new `player/emuspeed_snes_test.go` asserts the emitted text for each changed key, that a player's own `manual` frameskip stays and is reported, and that Fast and "Emulators' own" write none of the picture trades — and fails against the old table (checked: six assertions fail with the old keys restored), then passes. Not checked: a SNES game on a handheld — no frame rate was measured.
- **Three emulators' Fastest levels were writing values their cores do not have, and the N64 was still copying its depth buffer every frame.** Juka, 2026-12-01: "improving emulator as much as possible", the rest of the speed-profile audit against each core's own published option table. **PS1 (PCSX-ReARMed)**: Fastest wrote `pcsx_rearmed_gpu_thread_rendering = "async"`, and that core's table (`frontend/libretro_core_options.h`) offers exactly `auto`, `disabled`, `enabled` — its `frontend/libretro.c` compares against `enabled` and `disabled` only and sends anything else to `thread_rendering = -1` (Auto), so the GPU thread the level promised was never turned on. It writes **`enabled`** now, the documented value that runs the GPU's commands on a second core. **Dreamcast (Flycast)**: Fastest wrote `flycast_anisotropic_filtering = "off"`, and `core/libretro/libretro_core_options.h` lists `disabled`, `2`, `4`, `8`, `16` with `4` as the default — so 4x anisotropic filtering stayed on. It writes **`disabled`**. **N64 (Mupen64Plus-Next)**: Fastest never touched `mupen64plus-EnableCopyDepthToRDRAM`, whose default `Software` copies the depth buffer into emulated RDRAM every frame a game reads it; its own description is "Depth buffer copy to RDRAM (Off will trade compatibility for Performance)", so Fastest now writes **`Off`** — a per-frame copy removed, and a game that reads depth back loses that effect. `FromMem` (the middle step) and any other choice a player made stay, as everywhere else: written only where the file holds the core's own default, and a kept value is logged as theirs. None of the three has a crash-retry path to keep in step — their values go through `raScopeApply`, which puts the file back when RetroArch exits, including after a crash; the levels with a retry (GameCube, PS2) were not touched here. Backend: `player/emuspeed.go`; new `player/emuspeed_more_test.go` runs all three through `emuSpeedValues`/`raScopeApplyText`, asserts the emitted values, that a player's own `disabled`/`8`/`FromMem` survives and is reported, and that Fast and "Emulators' own" write none of it — and fails against the old table (checked: five assertions fail with the costless values restored), then passes. Not checked: a PS1, Dreamcast or N64 game on a handheld — no frame rate was measured. **Audited with nothing left to win**, in this pass or the two before it, from the cores' own tables: GameCube (every cheaper value is already the core's default; only the CPU clock is left and it stays unwritten), PS2 (took readbacks and deinterlacing last pass), PSP (took nearest filtering). **Not re-audited this pass**: the 8/16-bit and arcade cores, DS, Saturn, Jaguar and 3DO, whose levels write only the cores' `frameskip`/`auto` (plus DeSmuME's JIT, melonDS's threaded renderer, Virtual Jaguar's fast blitter, Opera's DSP thread); their key and value spellings were left untouched rather than changed on memory.
- **The PSP's Fastest level stops filtering every texture, in both PPSSPPs, and the Dolphin audit says GameCube has nothing left to win.** Juka, 2026-12-01: "improving emulator as much as possible", extending the PS2 pass to the other cores against their own published option tables. **PSP, JukaHub's own PPSSPP** (`ppsspp.ini`): Fastest now writes `[Graphics] TextureFiltering = 2` (Nearest) where the file holds PPSSPP's 1 (Auto), from `Core/Config.cpp` — `ConfigSetting("TextureFiltering", ... iTexFiltering, 1, ...).Choices(texFilteringNames, 1)` with `texFilteringNames = { "Auto", "Nearest", "Linear", "Auto Max Quality" }`, so 1 is what the emulator ships with (bilinear wherever the game asks) and 2 is nearest. **PSP, a RetroArch ppsspp core**: Fastest now writes `ppsspp_texture_filtering = "nearest"` for the file's `"auto"`, from that core's own table (`libretro/ppsspp libretro.cpp`: `"Texture Filtering", auto|nearest|linear|linear(FMV)`, auto first and so the default). Both drop the per-texel bilinear blend on the GE8300 — a sharper, more aliased picture and no lost effect, the same trade Fastest already makes for GameCube. A value that is not PPSSPP's default (Linear, Auto Max Quality) is someone's choice in its own menu and stays, and Fast and "Emulators' own" are unchanged. **Two PSP keys stop being counted on**: `ppsspp_lazy_texture_caching` and `ppsspp_spline_quality` are not registered by current ppsspp cores, so RetroArch wrote them and no core ever read them — they are kept only for the older core builds that do read them, which is why the ini path carries the same two trades (`TextureBackoffCache`, `SplineBezierQuality`) for the PPSSPP that actually plays PSP games here. **Dolphin has nothing left to win, with evidence**: every key the level writes is a real one in `Source/Core/DolphinLibretro/Common/Options.h` (including `dolphin_call_back_audio_method`, checked rather than assumed), and every cheaper value in its `Options.cpp` table is *already* the core's default — Skip EFB Copy to RAM, Skip XFB Copy to RAM, Early XFB Output, Fast Texture Sampling, Force True Color, Disable Copy Filter on at their defaults, Synchronize GPU Thread off, EFB Access Tile Size at 64, anti-aliasing None, anisotropy Off, internal resolution 1x — so Fastest would write values the core already holds. The one trade left is the CPU clock (100% → 50%), which stays unwritten for the reason it was dropped on 30 November: timing-sensitive games stall at their logo. Backend: `player/emuspeed.go`, `player/emuspeed_ppsspp.go`; new `player/emuspeed_psp_test.go` runs both paths — the ini plan from a file at PPSSPP's defaults and the core's options text from a file at the core's — and fails against the old tables (checked by removing the two entries: both new assertions fail), while a file holding the player's own Linear is left alone and the rest of the level still lands. Not checked: a PSP game on a handheld — no frame rate was measured and the sharper picture has not been looked at on a screen.
- **The PS2's Fastest level stops copying the frame buffer back and stops blending the fields.** Juka, 2026-12-01: "improving emulator as much as possible", performance before accuracy. Both values are ARMSX2's own from its published option table (`pcsx2-libretro/Main.cpp`, key and every allowed string taken from the source rather than guessed). **Hardware Download Mode** moves from *Unsynchronized* to **Disabled**, ARMSX2's own description being "ignores the transfer entirely": every other mode still copies the GPU's frame buffer into memory the EE can read, and Unsynchronized removes the wait, not the copy, so on a PowerVR GE8300 the copy and its flush were still there every frame a game read back. **Deinterlacing** is now **Off** on Fastest: Automatic and every blend mode cost at least a pass over a 480i frame, and Off shows the field the game last drew, so half the lines are gone on an interlaced game (a progressive one is unaffected). A value the file already holds that is not the core's default is still the player's and stays — *Unsynchronized* readbacks and *Automatic* deinterlacing are exactly what a player picks when Disabled breaks a game's read-back effect or Off looks wrong — as with every other trade in the level. The crash retry after a Fastest start now puts deinterlacing back with the rest of the core's own picture (`ps2AccuratePrepare`), and the card that explains such a crash names the two new trades instead of the old readback mode. Backend: `player/emuspeed.go`, `player/ps2_video.go`; `emuspeed_ps2_test.go` and `emuspeed_emit_test.go` pin both new values all the way into the options text RetroArch reads and that Fast carries neither. Not checked: a PS2 game on a handheld — no frame rate was measured, and neither picture change has been looked at on a screen. They remove work per frame, they do not make ARMSX2 compute faster.
- **The Xbox gets the speed level GameCube and PS2 have, and the boost stops skipping in silence.** Juka, 2026-12-01: "keep improving emulator especially Gamecube and PS and XBOX". hakuX is not a RetroArch core, so its level had to go into its own settings — and that format is not a guess: it is the port's published source. `port/platform/menu.c` (ToastedFrog2/hakux-trimui-smart-pro) writes `menu-settings` as `"%d %d %d %d %d"` — aspect, upscale filter, FXAA, colour preset, frame skip — through `write_setting()`, which writes the text and a newline to `<path>.tmp`, fsyncs and renames it over the file; `hakux_menu_init()` reads it back with `fscanf` and takes frame skip as on only when the fifth number is exactly `1`; `hakux_menu_frame_skip()` then makes the presenter update the panel every other frame (the port's README: "Skip 1 omits alternate display updates while preserving game rendering, texture generation and emulated timing"). `port/platform/profile.c` is why JukaHub writes the *global* `Data/ports/hakux/menu-settings` and never a per-game file: `hakux_profile_open()` tries `profiles/<TITLEID.VERSION>/<name>` and falls back to the installation's own, so a game whose player set a skip in hakuX's menu keeps it, and a `menu-settings` the menu would not accept (a sixth number, a value out of range, different syntax) is never written over. New **Settings → Games & emulators → Xbox speed** (`xboxSpeed`, Automatic/Fastest/hakuX's own; Automatic is Fastest, as GameCube's is) writes those five numbers with the picture fields kept and the skip on for one launch, journals the file's previous text in `xbox-speed-scope.json` before it changes, and restores it when the game's process group is gone — only where the file still holds exactly what JukaHub wrote, so a value hakuX or the player set since stays. **Render scale is deliberately not written**: its per-game override is read by `hakux_profile_bootstrap()` into `HAKUX_RENDER_SCALE`, but the global file is read by hakuX's own `hle_host_render_scale()`, which this port's platform code does not define, and the per-game file needs `TITLEID.VERSION` from the disc's `default.xbe` certificate (`hakux_disc_game_key()`), so the fact JukaHub still lacks is a proven global read path *and* a certificate reader for `.iso`/`.xiso`. Backend: `player/hakux_speed.go`, the row in `setmodel.go`; `hakux_speed_test.go` pins the parser (four or five numbers, ranges, a refused sixth), the emitted skip, the journal, the restore, that a file changed since survives, and that a file the menu would not accept is left alone. Nothing was measured — no handheld here, no frame rate and no picture looked at.
- **Heavy-game boost says what it could not raise.** The GPU half matched a devfreq node only when its name contained `gpu`, which is not what a Mali (`mali0`) or Adreno (`kgsl-3d0`) driver registers: the Smart Pro S's GPU stayed at its own governor and the log said nothing, exactly as a boost that worked would look. The match now accepts `gpu`, `mali`, `vivante`, `galcore`, `kgsl`, `panfrost`, `lima` and `drm`, in the plan and in the check that decides whether a value may be put back (`xboxBoostWritable`, so a widened node's restore and crash marker work too). Every category the boost wanted and did not write is now a line in its `boost on for …` log instead of a silence: no node at all (and which folder it looked in), a node that offers no performance governor and no floor, and a card read-ahead already at or above the boost's value. The plans moved to `player/xboxboost_plan.go` without a build tag so they can be tested off the handheld: `xboxboost_plan_test.go` builds a fake `/sys` (an undernamed `mali0`, an address-only node with only a frequency range, a memory node already at performance, parked cores, a card at 128 KB and one at 2048 KB, a write the kernel refuses) and fails when a plan writes what it should not, misses the node it should find, or when a refused write is not reported. Found while writing them: the category check compared write *file* names against node names, so a governor write counted as no write at all — fixed. Not checked on a handheld, and no frame rate was measured.
- **Faster game starts no longer raises a worker that had put itself behind, and the two thread teardowns are one.** Juka, 2026-12-01: the last known real bug in this path. `faststart_linux.go`'s step-forward reset every thread it found at the window's nice (10) or best-effort I/O level, so a thread that had chosen those values *before* the game — the library index's CRC pass, which lowers itself to nice 19 and the idle class — was raised to normal when the window closed. It now records the threads that existed at step-back and resets only those it moved (to their own values, where they still hold the window's) or that started during the window; a thread already at the values is left alone and says so (`JukaHub's thread N left at priority 10: it was there before the game`, debug log). The walk and the teardown moved out of the Linux-only file into untagged `player/hubthreads.go`, one implementation now used by both Faster game starts (`faststart_hub.go`) and the heavy-game boost (`xboxboost_hub.go`), which had already been fixed separately — the drift is what produced the bug. `faststart_hub.go` is untagged and takes the same seams the boost does (`xboxBoostTaskRoot`, `xboxBoostThreadNiceSet`/`IOPrioGet`/`IOPrioSet`), plus `fastStartIsSoundThread` for SDL's sound threads, so the whole path is driven by a fake thread directory rather than /proc; the Linux file keeps the read-ahead plan and the `comm` check and wires the seam in `init()`. New `player/faststart_hub_test.go`: a thread already stepped back keeps its values through step-back and teardown with the skip line (this fails on the old code), SDL's sound thread is never touched, a thread that started during the window is stepped back and reset to normal, a priority set to 4 during the game is kept while its I/O class is put back, and a teardown with no step of its own puts nothing back and leaves the other path's threads alone. Swept the rest of the package for the same shape — a teardown that resets a thread purely because its value equals the stepped-back one: `libindex_watch_linux.go` and `sdmove_linux.go` lower their own worker and never put it back, `uiprio_linux.go` sets the screen thread once, and the remaining `Setpriority` calls are on child process groups (`screenrec`, `syncthing`, `tailscaled`) or the game's own process (the boost's message); there is no other instance. The boost's existing tests pass unchanged. Not measured: no device, no frame rate.
- **The Xbox boost's background half now acts or says why, and proving it found two real bugs.** Juka, 2026-12-01: the foreground categories (cores, GPU, memory, card, priority, cluster, swap) were pinned; the half that runs beside the game was not, because every step reached into JukaHub's live caches, a live recognizer or `/proc`. Each is now behind a seam: `xboxBoostFreeOSMemory`, `xboxBoostPrefetchState`/`xboxBoostPrefetchStop`, `xboxBoostScanning`/`xboxBoostScanStop`, `xboxBoostSpeechStop`, `xboxBoostDropCaches`, `xboxBoostEvictCaches` (caches emptied for the game), `xboxBoostTaskRoot` with the thread nice/ioprio calls, and `xboxBoostNetRoot`/`xboxBoostLookPath`/`xboxBoostRunCmd` for `iw`/`iwconfig`. The thread bookkeeping moved out of the Linux-only file into `player/xboxboost_hub.go` and the radio code into `player/xboxboost_wifi.go`, both without a build tag (the Linux file keeps the kernel calls and `SchedSetaffinity` pinning). Every category now answers either way: `JukaHub's caches emptied`, `video link prefetch stopped (2 link(s))` / `no video link prefetch to stop`, `media library scan stopped` / `media library not scanning`, `speech recognizer stopped` / `speech recognizer not running (nothing to stop)`, `page cache dropped` / `page cache not dropped (JukaHub is not root here, or the firmware keeps it)`, `JukaHub's N threads behind the game` / the reason none moved, and on a stream `Wi-Fi power saving off (iw:wlan0)` / `already off on wlan0` / `no wireless interface to unpause (looked in /sys/class/net)` / `no iw or iwconfig`. **Bug 1, found by the tests:** at the end of a boosted game, `xboxBoostStepForward` reset *every* thread it found at the boost's nice or idle I/O class — including a thread that had put itself there before the game started and was never moved (the library index's CRC worker), so a deliberately quiet worker was raised. It now records the threads that existed at step-back and resets only threads that started during the game. **Bug 2, found by the linux/arm64 target check:** `faststart_linux.go` still called the old `xboxBoostThreadNice(tid)` signature, which the Windows build never compiles — two sites fixed to the new `(root, tid)`. New `player/xboxboost_background_test.go` drives the background half with fakes: every category acting on its fake (caches, prefetch with its count, scan, recognizer, page-cache drop, Go heap), every category's "nothing there" line distinct, a stream's radio switched off and recorded in the crash marker and switched back on at the end, a radio already unpaused left alone with its own line and nothing written, no interface and no tool each named, and JukaHub's threads stepped back (nice and I/O class, a thread already behind left) and put back — with a priority someone changed during the game kept. What is not put back is stated in the code and the docs: the prefetch, scan, recognizer and page-cache steps are one-way, JukaHub's own work rather than a person's setting; the radios live in the crash marker because they outlive the process, and the threads' priorities die with JukaHub. Not measured: no device, no frame rate, no picture.
- **Every Xbox-boost category now acts or says why, and the handheld target is built rather than assumed.** Juka, 2026-12-01: "keep improving emulator especially Gamecube and PS and XBOX", the follow-up that asked for the boost to be proven on its real target. The boost's sysfs half was already tested against a fake tree (`xboxboost_plan_test.go`); the rest of the session had no test at all, so a pin or a priority that quietly did nothing was invisible. `xboxBoostFastCPUs` and a new `xboxBoostFastCluster` moved out of `xboxboost_hub_linux.go` into the build-tag-free `xboxboost_plan.go` (the untagged `started()` needs them, and `xboxBoostPinMin` moved with them — the split was wrong the day the plans left the Linux file), and each answer a category can give is now a detail line: the game at priority −5, or `priority unchanged (…)`; the fast cluster it was held to, or which chip it found instead (one policy, every cluster at one clock, a fast cluster under four cores) via `xboxBoostFastCluster`/`xboxBoostFastClusterNote`; `all cores left to the game (PS2 with every core)` where that trade is declined; and `xboxBoostSwapNote` for the swap setup's four outcomes (no compressed swap on this kernel, already under way this run, Extra memory off, its own quiet moment). `xboxBoostRenice` is a variable so the refusal can be provoked. New `xboxboost_apply_test.go` pins them on fake trees and, above all, pins the end of a game: the restore puts back exactly the writes that landed (a woken core, a widened `mali0` governor, a 1024 KB read-ahead) and leaves a value someone set during the game (`msm-adreno-tz`) alone, and the crash marker covers exactly those same categories — every one applied, none the boost does not write — and `xboxBoostRecover` puts all three back and removes itself. The firmware's music service is not a JukaHub write: the hakuX launcher stops and restores it (`hakux_handoff.go`), so there is nothing here for the boost to log. And the target: `player/xboxboost_linux.go` was only ever "verified by inspection" because the whole-module cross build dies on go-sdl2's cgo constraint. With a zig cross C compiler (`CC="zig cc -target aarch64-linux-gnu"`), `pkg-config` files staged from the project's own SDL2 SDK, and a header shim for the one Windows branch SDL's mingw build takes, `GOOS=linux GOARCH=arm64 CGO_ENABLED=1 go vet .` now compiles every package for the handheld's real target — the linux-tagged boost, the hakuX writer, and the tests — and exits 0. The final link needs aarch64 SDL2 libraries this machine does not have, and the arm64 test binaries cannot be run here; see the report's caveats. Nothing measured: no frame rate, no picture.
- **The two new trades are pinned all the way into the core's options text.** `player/emuspeed_emit_test.go` runs the level's values through `raScopeApplyText` from a file at the cores' own defaults and asserts the text RetroArch reads holds `armsx2_dithering = "Off"` and `dolphin_efb_emulate_format_changes = "disabled"` under Fastest, that Fast carries neither, and that a dithering the player set (`Scaled`) is kept and reported as theirs. Writing it found the Dolphin writer rewriting a value that is already equal (deliberate: it writes what the level wants), so the test asserts the value never flips rather than that nothing is written.
- **Two more per-pixel costs come off the PS2 and GameCube pictures.** Juka, 2026-12-01: "keep improving emulator especially Gamecube and PS and XBOX... we do not care about accuracy but care more about raw performance." Both new trades are the emulators' own fastest documented value, written only where the options file holds nothing, the value written here, or one of the core's own defaults — a value the player set still wins. **PS2 speed → Fastest** now turns **Dithering** off (`armsx2_dithering`): the *Unscaled* default mixed the PS2's dither pattern into every fragment on the GS, which hid the banding of a 16-bit output on a TV and is per-pixel work a PowerVR GE8300 has nothing to spare for, so a sky or a gradient can now show its bands. **GameCube speed → Fastest** stops emulating **EFB format changes** (`dolphin_efb_emulate_format_changes`): Dolphin watches the frame buffer's format and re-checks its copies whenever a game switches it, which is a comparison on every draw and a copy whenever the guess was wrong; off, an effect that switches format mid-frame keeps drawing with the last one. The PS2 crash retry restores the core's own dithering with the rest of its picture (`ps2AccuratePrepare`), and a GameCube game that boots wrong gets format changes back in its own options file, which a level never touches — `player/emuspeed.go`, `player/ps2_video.go`, `player/dolphin_speed.go`; `emuspeed_ps2_test.go` pins the new option and that Fast keeps none of the picture trades, `dolphin_speed_test.go` that format changes are Fastest-only and that a file at Dolphin's own default is written over. Not checked on a handheld and no frame rate was measured: both remove per-fragment or per-draw work rather than make either emulator compute faster, and neither picture change has been looked at on a screen. **Xbox is unchanged in JukaHub's layer**: hakuX's only speed dials (render scale, frame skip) live in its own in-game Menu, whose per-game profiles are the emulator's own format, and an Xbox game already gets Heavy-game boost's whole machine.
- **GameCube's Fast level stops paying for work its picture never sees.** Juka, 2026-12-01: "we want it to run at maximum speed... are there any speedhacks we can do? We do not care about accuracy but care more about raw performance." VI Skip (the one real frame-skipping hack Dolphin has, and what the first half of that question asked for) has been part of **Fastest** — and so Automatic — since 30 November; this takes the rest of the waits the core offers. **Fast** now turns **EFB Scaled Copy** off (`dolphin_efb_scaled_copy`): Dolphin upscales every frame-buffer copy to the internal resolution before a game can use it, and at x1 native the copy is already that size, so the upscale was a fullscreen blit per copy that changed no pixel. It also writes the **texture cache** at Dolphin's fastest level (`dolphin_texture_cache_accuracy` = 128, "Fast" in older builds) so a file left at Middle by an old build comes back to the cheap one — a player who chose *Safe* over a glitching texture keeps it — and puts **frame timing** on the timer (`dolphin_precision_frame_timing` off) instead of a busy-wait spinning one of the four slow cores. **Fastest** adds **fog off** (`dolphin_disable_fog`): every fogged fragment loses its blend and its per-pixel distance term on a PowerVR GE8300 that has no room for either, and distant scenery loses its haze. Every one of them is Dolphin's own default written over only where the file already holds a default, so a value the player set wins, as with the rest of the level. `player/dolphin_speed.go`; `dolphin_speed_test.go` pins the three new Fast trades, that fog is Fastest-only, that a "Middle" cache comes back as "Fast" and a "Safe" one does not, and that the three stay out of Fast's picture-free promise. Not checked on a handheld and no frame rate was measured: a scaled copy and a busy-wait are work removed rather than speed produced, and nothing here can make an A133P play a GameCube game faster than Dolphin's own JIT does. The two alternatives that come up for a slow ARM chip do not exist on this hardware: there is no libretro GameCube core but Dolphin (`dolphin`, `dolphin-emu`), and standalone Dolphin or the MMJR forks have no Vulkan to use here — the GE8300's driver offers OpenGL ES 3.2 only, which is why a start already pre-seeds the OpenGL ES driver (`dolphin_speed.go`).
- **PS2 speed trades the picture, not the crash-prone hacks.** Juka, 2026-12-01: "Improve emulator speed even further for Gamecube and PS2. For PS2 … it says cycle skip is not on by default, this may cause crash". That notice is PCSX2's own, shown whenever the EE cycle rate or cycle skip is off its default — the two speedhacks **PS2 speed → Fastest** used to write. Fastest now leaves both at PCSX2's timing, so the notice is gone, and takes the speed from the GS instead, which is what an A133P actually runs out of: hardware mipmaps off (`armsx2_mipmapping`), textures sampled nearest (`armsx2_texture_filtering`), no trilinear blends (`armsx2_trilinear_filtering`), on top of the minimum blending and unsynchronized GS readbacks it already set. A game that wants the cycle hacks back sets them in RetroArch's Core Options for itself and they stay. The crash retry after a Fastest start now restores the core's own picture (accurate blending and readbacks, mipmaps and trilinear back, the BIOS intro) rather than the cycle timing, since that is what the level changes. Backend: the ARMSX2 table `emuSpeedCoreTables` (`player/emuspeed.go`), `ps2AccuratePrepare` / `ps2AfterGame` (`player/ps2_video.go`); `emuspeed_ps2_test.go` pins the new options and that no level writes the cycle hacks. Not checked: a PS2 game on a handheld — no frame rate was measured, and the picture trades have not been looked at on a screen. Cycle skipping can still be chosen per game in RetroArch's Core Options, with PCSX2's own warning then expected.
- **GameCube speed takes three more trades.** Fastest now samples textures nearest (`dolphin_force_texture_filtering_mode`), defers EFB access invalidations (`dolphin_efb_access_defer_invalidation`) and pushes audio asynchronously instead of once per frame (`dolphin_call_back_audio_method`), beside the disc-transfer and frame-presentation trades it already set. The first blurs every texture, the second can lose an effect that reads the frame buffer, the third can crackle where the synchronous path simply ran slow. `player/dolphin_speed.go`; Fast and "Dolphin's own" are unchanged. Not checked: a GameCube game on a handheld, and no frame rate was measured.
- **GameCube's Fastest level takes the last two waits out, and its first launch.** Juka, 2026-12-01: "we want it to run at maximum speed... are there any speedhacks we can do?". **Fastest** (what Automatic means) now also writes **Speed Up Disc Transfer** (`dolphin_fast_disc_speed`: a game's disc reads are no longer held to the drive's real speed, so a load or a streamed texture stops waiting on the card) and **Rush Frame Presentation** (`dolphin_rush_presentation`: a finished frame goes to the presentation thread at once instead of waiting for its slot, so a frame the GPU took long over does not hold the next one back — the picture can tear or jitter). Both are Dolphin's own defaults off, so a value the player chose still wins. A card RetroArch has written no core options file on yet used to get none of the level: the first GameCube game after install ran Dolphin's own options, VI Skip and every other trade off. The core's own file is now made for that launch and given the level (`player/dolphin_speed.go`), with the values put back when RetroArch exits as every level's are. VI Skip is also one of the trades a crash hands back now (`player/dolphin_crash.go`): Dolphin's own warning is that it "can cause freezes and compatibility issues", so a game that ends on a fatal signal gets it off in its own options file beside the EFB trades, and the card names it. The emulated CPU's clock stays at 100% — at 50% timing-sensitive games stall at their logo (Luigi's Mansion at the Nintendo logo) — and that trade, the largest one left, is still the player's to make for a game in RetroArch's Core Options. Not checked on a handheld, and no frame rate was measured: neither new option adds CPU, so they remove waits rather than make Dolphin compute faster.
- **A/B reaches the games, not just the menus.** The shell's face buttons are mirrored by the firmware, and JukaHub corrects that for its own screens only, so a port or an OldBits game still saw the raw mapping and the button printed A answered as B. A launch now exports `SDL_GAMECONTROLLERCONFIG` built from each connected pad's own SDL mapping with **a**/**b** (and **x**/**y**) swapped whenever JukaHub's screens swap them, so SDL2 programs start with the buttons the way the shell shows them; Settings → Games → **Swap A and B** stays the switch, and its note says games follow it. Programs that read the pad without SDL2 keep their own mapping — nothing in JukaHub can rewrite that. Backend: `player/portpadswap.go`, hooked into `portLaunchEnv` (`ports.go`); `portpadswap_test.go` checks the mapping rewrite and when it is exported. Not checked: a port or OldBits game on a handheld.
- **GameCube's Fastest level turns on VI Skip.** Juka, 2026-11-30: "we want it to run at maximum speed". **Fastest** (and so Automatic on the Smart Pro, Brick and Brick Pro) now also writes **VI Skip** (`dolphin_vi_skip`, Dolphin's VBI Skip), **GPU Texture Decoding** (`dolphin_gpu_texture_decoding`, textures decoded on the GPU instead of the CPU), **Immediate XFB** (`dolphin_immediate_xfb`, the console's picture presented as soon as it is drawn rather than copied to RAM and shown a frame later) and **Disable EFB to VRAM** (`dolphin_efb_to_vram`, frame-buffer copies kept in memory the GPU already has) beside the trades it already made — two copies per frame fewer, and a game that reads its own output back shows it late or not at all. The crash fallback (`player/dolphin_crash.go`) now hands Disable EFB to VRAM back at Dolphin's value with the other accuracy trades, and its card names it. VI Skip is the one real frame-skipping trade the core offers: when Dolphin falls behind it skips vertical-blank interrupts, so a slow game can skip frames instead of dragging its audio, and Dolphin's own warning is that it "can cause freezes and compatibility issues" — a game that freezes gets it set back to Disabled in RetroArch's Core Options, and a value the player set there still wins over the level. GPU texture decoding costs no accuracy and does not change a game's picture. **Fast** stays as it was (it promises to change no picture), and "Dolphin's own" still writes nothing. `player/dolphin_speed.go`, and the Fastest row's note in Settings now names all of them; the crash fallback's wording in `player/dolphin_crash.go` no longer mentions the half-clock trade it had already stopped writing. Not checked on a handheld, and no frame rate was measured: VI Skip does not add CPU, so it can only make a game advance closer to normal speed, with a choppier picture.
- **Chat answers a typed question without a Groq key.** The Juka AI tab no longer refuses what you type when no Groq key is stored: the question goes to the device instead — the read-only device tools when one fits and they are on, then the installed offline model, which now answers any text question rather than only device ones (`aiLiteWanted` no longer insists on device tools, `aiLiteRunChat`'s reply is prefixed "Offline answer." when the tools are off). When neither can answer, the reply names both ways out — install **Offline answers** in Settings → Voice & AI, or add a Groq key — instead of "Add your Groq API key". Pictures and files still need Groq (its vision models read them), and the tab keeps its **Add a Groq API key** banner, the Y "Add key" hint and the Groq status line. Ask Juka about a Community message now always switches to the AI tab. Backend: `chatstate.go`, `aiagent.go` (`aiOfflineNothingText`), `chatactions.go`; `ai_offline_chat_test.go` checks the routing and the wording. Not checked: a real question with no key on a handheld (no offline model installed here), so the offline answer itself was not seen on a device.
- **PS2 speed and memory.** ARMSX2 now starts with its own **Show FPS**
  counter on (Core Options → Show FPS), and JukaHub's **Fastest** PS2 level
  also sets **Blending Accuracy: Minimum** and **Hardware Download Mode:
  Unsynchronized**, the two trades ARMSX2 documents as able to break effects;
  a value the player set in RetroArch still stays. **Extra memory (swap)**
  now puts a 3.8 GB `jukahub.swap` below zram when a 1 GB handheld has the
  room, replaces an older 512 MB file instead of keeping it, and raises zram
  to 768 MB. Not checked on a handheld.
- **Backlog triage, no feature shipped.** None of the 11 open `player/MODERNIZATION.md` tasks could be completed and verified in this pass; the per-task reasons are in MODERNIZATION.md. No code or measurement behaviour changed, and the 398/321/71/6 sweep and its tests remain exactly as verified.

### Fixed

- **JukaHub no longer closes soon after it starts on a card with a large disc image: a library scan reads no game file for the ROM organizer any more, and the organizer's duplicate check runs only when asked, in the background, without ever holding a file in memory.** Reported 2026-12-03 (JH-8V5CP8): JukaHub closed unexpectedly on a TrimUI Smart Pro with 13,557 games, and the crash report ended in Go's fatal `out of memory` (`runtime.sysMapOS`) under `os.ReadFile` → `romHash` (`player/romorganize.go`) → `findROMDuplicates` → `buildGameLibraryWith`, asking for 774 MiB at once on a handheld with 974 MB of RAM. The ROM organizer added the same day hashed every game on every library build (the Games library, Home, Nearby and the collection tools each build one, several at a time, on their own threads), and `romHash` read each file whole only to hash its first 1 MB, so the first game larger than the free memory ended the process; that error cannot be caught. The builds also wrote the organizer's list from those threads while the render thread read it. A build now only hands the organizer the scan's names (`romOrganizeNoteScan`, through `tbxPost`, keeping what the last check found for files still listed). Detect duplicates (`romOrganizeStartDetect`) runs the check on a thread of its own at the lowest CPU and I/O priority, which waits while a game runs, and the check reads as little as it can: a file whose size no other file has is never opened, files of one size are compared by their first 64 KiB, and only files still alike after that are hashed whole, streamed through one 64 KiB buffer. A copy is therefore an exact byte-for-byte match (the old first-1-MB hash, without the size, called different files that began alike copies). What a check read is kept per file with its size and time, so the next check reads only what changed; `.cue`/`.gdi`/`.m3u` sheets and launcher scripts are left out, as their bytes say nothing about the game. The organizer screen shows `not checked yet`, `checking…` or the count, and a toast gives the result. Static checks only; not yet run on a handheld.

- **The Live TV channel list no longer traps the D-pad: at the top of the list Up steps to the element above, and at the last row Down steps to the element below (Load Playlist), so the Load Playlist button is reachable with the D-pad alone, not only with the right stick.** Juka, 2026-12-03: `player/main.go` (keyboard and controller paths) steps element focus from the Live TV list at its edges, so focusing the Load Playlist button and pressing A runs its `iptv_load` trigger and reloads the stock or local playlists.
- **An OldBits game no longer refuses to start because the firmware put SSH back a moment after JukaHub stopped it, and a port start now ends every one of the firmware's network servers.** Reported 2026-12-03 (JH-A2YAWX): OldBits - Futurama on a TrimUI Smart Pro (stock 1.1.0) ended after 300 ms with exit status 3, and the port log ended with the game launcher's own `[launcher] refused: system SSH is on (turn it off to play)`. JukaHub's log showed the hand-off had stopped the servers and they were `running again by itself` before the restore ran: the firmware supervises its FTP, SSH and SFTPGo services, so killing the process once is not enough and the launcher's check, made a second later, still found SSH up. The hand-off script (`hakux_handoff.go`) now stops SSH once more right before it starts the launcher — `sshd`, `dropbear`, `dropbearmulti` by `pidof`, `SIGKILL` — and keeps killing a server the firmware starts again for the launcher's first 20 seconds, so its own check sees the machine without SSH. It does this only when the restore script JukaHub left for the game holds an SSH server (`grep -q "SSH server" "$RESTORE"`), so SSH is started again with the game's end and a card whose SSH was off stays off; the watch ends with the game. Every port start beside JukaHub (`portreclaim.go`) now ends the firmware's whole network-server set, not only SSH and FTP — Telnet, Samba (`smbd`/`nmbd`), SFTPGo, File Browser and a Syncthing that is not JukaHub's — and the port's exit starts each one again from its own program and arguments; `portReclaimDaemonSweep` runs once more just before the exec, after JukaHub's memory hand-back, and logs `… came back before the start and was stopped again` when a supervised server had to be ended twice. That is the port half of "kill off as many processes as possible": a native port (Streets of Rage 4 among them) now starts with the firmware's file-sharing and SSH servers gone, their memory and wakeups given to the game. Backend: `player/oldbits_handoff.go` (`SSHOff`), `player/hakux_handoff.go` (`SSH_OFF`, `ssh_stop`, `ssh_guard`), `player/portreclaim.go` (the rules), `player/portreclaim_linux.go` (`portReclaimDaemonSweep`), `player/ports.go`; `player/hakux_handoff_test.go` pins the flag, the restore-script guard and the stop-before-the-launcher order, and `player/portreclaim_test.go` the wider server table. Not checked on a device: no handheld was attached, so whether the firmware's supervisor lets the 20-second watch win is the next report's answer; the address of the respawner itself was not found from here.

- **Every OldBits launch from JukaHub asks OldBits Hub for a fresh launch ticket, even when the launcher on the card came from an older build.** Reported 2026-12-03 (JH-8Q7Y8S): OldBits - Futurama on a TrimUI Smart Pro ended after 700 ms with `[launcher] game ended rc=1 after 0s` and the game's own `#5532`, from a 618-byte launcher an older JukaHub wrote, which runs the Hub's launcher without the Hub's `lbhub --sx-run <game>` step. The hand-off's ticket step was skipped whenever the launcher on the card mentioned `--sx-run` (a launcher this build writes), so a card whose launcher had been rewritten by an older build got no ticket at all. `oldBitsHandoffTicketSpec` now returns the Hub's `lbhub`, the game and the Hub's folders for every OldBits hand-off start, and the hand-off script writes the outcome to the port log as well as its status (`JukaHub: OldBits launch ticket: <game>`, or `… launch ticket failed (…); open OldBits Hub once and try again`), so the next report shows whether the ticket was asked and whether it landed. Backend: `player/oldbits_handoff.go`, `player/hakux_handoff.go`; `player/oldbits_handoff_test.go` now pins that a launcher that asks its own ticket gets one from the hand-off too. Not checked on a device: whether the stale ticket is what `#5532` means is still inference from the Hub's own menu asking before every launcher; no handheld was attached.

- **A PortMaster port starts with its own libraries first on its library path, so a port that ships libSDL2, a codec or its engine's library loads its copy instead of the firmware's.** Juka, 2026-12-03: "improve launching of PORTS (from portmaster)....make sure to use correct libs". PortMaster's port scripts put `libs.aarch64`, `libs` and `lib` from the port's folder in front of the firmware's `LD_LIBRARY_PATH` themselves, but JukaHub launched with the firmware's path alone, so a script that does not set it (some do not, and the firmware launcher runs the script before that line would) found the firmware's copies — an older libSDL2, a missing codec, a symbol a newer build needs — and died or ran badly. `portLibEnv` (`ports_env.go`) now prepends the port's own folders, in PortMaster's order and only the ones that exist, before the launch: only the architecture this build runs as is named (`libs.aarch64` on a Smart Pro), so a `libs.armhf` beside a 64-bit port cannot put 32-bit copies of the same SONAMEs in front of the ones the loader needs; folders already on the path keep their place and nothing is added twice, since the script's own later export still wins; an empty entry in an inherited path is dropped; and the launch log says `the port's own libraries first on LD_LIBRARY_PATH: <folders>` so a report shows which ones the port used. PortMaster's own app is left to its `launch.sh`, which sets its library path up itself, and OldBits' firmware route is untouched. Backend: `player/ports_env.go` (`portArchLibDirName`, `portLibDirs`, `portLibEnv`, called from `portBuildLaunchPlan`); `player/ports_libs_test.go` pins the order, the architecture filter, a port without library folders, an inherited path keeping its order with the empty entry dropped (an environment that already has the folder adds nothing), and the plan-level result — the documented `LD_LIBRARY_PATH`, the log note, and an OldBits launch getting none of it. Not checked on a device: no handheld was attached here, so whether a particular port on the card is one whose script leaves the path alone is still that card's to show.

- **A voice clip recorded in Chat keeps the whole voice: it is recorded at the microphone's own 48 kHz instead of the 16 kHz a call needs, so what arrives is not narrowed to the telephone band.** Juka, 2026-12-03: "improve sound quality when recording sound during chat". Every voice feature shared one capture stream at 16 kHz (`micRate`, the rate a Voice room's Opus frames and the speech recognizers take), so a clip kept for the player and the people they send it to stopped at 8 kHz — dull, with the top of the voice and every sibilant gone. The microphone now takes its rate per stream (`micStream.rate`): a call and voice typing still open at 16 kHz, and a clip opens through `micOpenClip` at `micClipRate` (48 kHz), the rate audio hardware records natively — same device choice, same silence check and channel choice, so nothing about which microphone works changes. The whole capture path follows the stream's rate: SDL is opened with it, arecord with `-r` at it, one read and the arecord pipe keep their two seconds at it, and the left/right/average choice still takes half a second of voice at it. A clip is written as 48 kHz mono 16-bit WAV (`chatVoiceClipRate`, the same `vkEncodeWAV` the voice typing files use), about 11 MB for the full two minutes, inside the 20 MiB every chat server takes by default; the clip's length cap, minimum length and read buffer all count at the new rate. Backend: `player/voicemic.go` (`micClipRate`, `micOpenClip`, `micStream.rate`, `rateOrMicRate`, `micPipeMaxBytesFor`, the picker's `need`), `player/chatvoiceclip.go`; `player/chatvoiceclip_test.go` pins that the clip rate is 48 kHz and above the call's, that a full clip fits the upload limit, that the WAV header carries the rate and its length adds up, that the arecord buffer grows with the rate, and that the channel choice still settles after half a second of voice at that rate. Not checked on a device: no handheld was attached here, so whether the Smart Pro's codec opens at 48 kHz directly (or falls through to the `plughw` candidate, which converts) is still the card's log to show; calls stay at 16 kHz on purpose, and unchanged.

### Added

- **PS3 Night theme.** A PlayStation 3 (XMB) palette is now a colour theme: deep blue-black page, glossy blue bars, white type and the PlayStation blue as the accent. `player/themes.go`. Not checked on a handheld.

- **Emulators page tidied.** Firmware folders named `_theme`/`_sample` (templates and sample scripts) no longer show up as emulator tiles, and the raw Dolphin core row no longer duplicates the GameCube/Wii tiles — Dolphin is the GameCube/Wii emulator, so it is represented once, by those console tiles (which already say "Dolphin"). `player/emulators.go`. Not checked on a handheld.

- **OldBits games have their own tiles.** The OldBits console in Games no longer holds only the Hub: every game OldBits Hub installed is listed there under its own name (**Black**, **Guitar Hero**, …) and starts straight from JukaHub, without opening the Hub first. The Hub keeps games in an `oldbits` folder next to the ports folder; JukaHub reads it, finds each game's program, and writes a one-line launcher per game in a `Ports/OldBits` subfolder that `cd`s into the game's folder and runs it, so the launch goes through the normal port path (screen hand-off, audio pin, pad mapping, log, playtime, in-game menu). A game that is uninstalled loses its tile, and the hub and its games are no longer listed a second time under **Ports**. Backend: `player/oldbits_games.go`, `libraryAddOldBitsGames` / `launchPortLibraryGame` / `portLibraryTitle` (`ports_library.go`), the Ports panel filter (`ports.go`); `oldbits_games_test.go` checks the scan, the program it picks, the generated launcher and the removal. Not checked: a real OldBits game started this way on a handheld — no card with the Hub's games folder was available here.

- **OldBits games appear the moment the Hub closes.** The Hub installs and removes games while it runs, and JukaHub read its `oldbits` folder only when the library was scanned, so a game installed in the Hub was missing from Games → OldBits until the next scan or a restart. A launch of the Hub now remembers the games it started with (`oldBitsNoteHubLaunch`, from `startPortScript` in `player/ports.go`), and when it exits the launchers are written again, an open library rescans, and the change is named — "Black added to Games → OldBits", "Ty removed from Games → OldBits", or a count when the Hub did both (`oldBitsHubExit` / `oldBitsGameDiffNote` in `player/oldbits_games.go`, called from `portAfterExit` in `player/ports_manage.go`). A first-launch install also replaces the console's "OldBits Hub (install)" row with the Hub at once instead of on the next visit (`oldBitsEnsureInstalled`, `player/oldbits_install.go`). Backend: `player/oldbits_games.go`, `player/ports.go`, `player/ports_manage.go`, `player/oldbits_install.go`; `oldbits_games_test.go` pins the wording and that a Hub exit writes the launcher of the game it just installed. Not checked: a Hub session on a handheld — no card with OldBits Hub was available here, so nothing was installed through it.

- **Chat is Main's third app.** On the Tabs Home the Main page lists **Chat** right after **Settings** and **All apps**, ahead of Trophies and RetroAchievements, so the community tab and Juka AI are two presses from the page Home opens on. `player/hometabs_items.go`. Not checked on a handheld.

- **Discord is Main's third app.** The Tabs Home's Main page now lists **Discord** right after **Settings** and **All apps**, ahead of Chat and the rest, so the community server people come back to is one press from the tab Home opens on; the tile opens the community chat the Discord token serves. `player/hometabs_items.go`, `docs/HOME_TABS.md`. Not checked on a handheld.

- **Any emulator can use the swap space.** The Extra memory (swap) setup now also runs before an emulator started straight from the Emulators page or a tile or a voice command (`launchEmulatorEntry`), so a 1 GB handheld that launches an emulator outside the library gets the same compressed swap in RAM / file on card as a library launch does; the library path had it, this one did not. `player/emulators.go`; `player/memswap.go`. Not checked on a handheld.

- **The keyboard offers a Groq key without taking the offline path away.** When voice typing writes a clip out with the bundled recognizer (no Groq key), the on-screen keyboard's strip says **"Typed offline — a Groq key makes voice typing faster"** once per keyboard after the words are in the field, with the key sheet one press away on the strip and the focus left where the person was typing; while the clip is transcribed the strip says **"Transcribing offline…"**. The two dead ends now name both paths — "Voice typing needs a Groq key or offline speech — Settings → Voice & AI" and "Offline speech isn't installed yet — install it in Settings → Voice & AI, or add a Groq key" — and offer to open Settings, and the offline recognizer still types the words in every case. Backend: `vkvoice.go` (`vkVoiceGroqNudge`, the sending label, `vkVoiceToggle`, `vkVoiceErrorText`); `ai_offline_chat_test.go` checks the nudge appears once per keyboard, keeps the focus and does not appear when a key is stored. Not checked: a recorded dictation on a handheld (no microphone to record with here).

- **The Pak Store's catalogue is in the Packages store.** The store now fetches the NextUI Pak Store's own `storefront.json` as well as the JukaLang registry — the catalogue NextUI and NX Redux (same pak format, same store) install from — and lists the paks that state they support the platform in hand and are tools (type `TOOL`): they sit on a **NextUI paks** shelf with its own filter chip and turn up in search, with the pak's own version, author, description and release notes for that version. **Install** takes the repository's release asset (`<repo_url>/releases/download/<version>/<release_filename>`), unpacks and verifies it like any package, adapts the pak (the `pkgpak.go` wrapper) and publishes it to Apps, so community tools no longer need a PC or the Pak Store itself. Pulled (`disabled`) and experimental entries, emulator paks (`EMU`, which belong in `Emus/` on a firmware that boots systems from it) and paks for another platform are left out; a storefront fetch that fails costs only the paks, and the merged list is cached so they are there offline. NX Redux ships its own paks inside the firmware and updates them with it, so this adds the community catalogue rather than re-listing the built-ins. Backend: `player/pkgnextui.go`, merged in `pkgFetchTask` (`pkgstate.go`); `pkgnextui_test.go` checks the platform/type/disabled/experimental filtering, the release URL for repositories written with or without a scheme, a trailing slash or `.git`, and that merging keeps the registry's own entries. Checked: `go build .` and the new tests (plus the `player` suite's usual pre-existing failure). Not checked: a handheld — no pak installed this way has been run on a device.

- The Packages store installs NextUI / NX Redux / MinUI paks on the stock OS: a `<Name>.pak` folder with a `launch.sh` (usually under `Tools/tg5040/`) has its script moved to `launch.pak.sh`, gets a small `launch.sh` that exports NextUI's launcher variables (`SDCARD_PATH`, `PLATFORM`, `DEVICE`, `SYSTEM_PATH`, `USERDATA_PATH`, `LOGS_PATH`, …) and puts the pak's `bin/<platform>` and `lib/<platform>` first on `PATH`/`LD_LIBRARY_PATH`, and a `config.json`; it is then copied into Apps like any other package app and removed with its package. A pak zipped with its own files at the top (`launch.sh` and `pak.json` beside each other, as josegonzalez's paks are) is the package itself and is named from `pak.json`; a pak whose `pak.json` lists platforms without this device's is skipped. Emulator paks (`Emus/`) and paks for another platform folder are left alone. Backend: `pkgpak.go`, hooks in `pkgapps.go`; `pkgpak_test.go` checks the wrapper, the other-platform and Emus skips, running twice, publishing and removal, and a folder that already has a `config.json`. Not checked: the full client build (SDL2 is missing where this was written; the new files and their tests build and pass in isolation) and a real pak on a handheld; a pak that needs NextUI's own `minui-list`/`minui-presenter` and does not ship them will still fail.

- **All apps on Home's Main tab.** The Tabs Home's Main page now has an **All apps** tile right beside **Settings**, opening the same grid the Start menu's first Screens row does — every screen, game, tool, plugin and device action in one place, one press from the tab Home opens on. `player/hometabs_items.go`, `docs/HOME_TABS.md`. Not checked on a handheld.
- **All apps**: Start → Screens → **All apps** (the menu's first row) opens every row of the Start menu in one grid — screens, games, tools, plugins and device actions, in the menu's own group order — so finding an entry no longer means opening a group and scrolling its list. The row opens through the same helper as the menu's own rows (`startMenuActivateEntry`), so actions, the Tools hub and the offline refusal behave identically; the grid is built from `startMenuGroups`, so Kiosk/Kid mode and missing backends filter it the way they filter the menu, and All apps leaves itself out. `player/allapps.go`, documented in `docs/CONTROLS.md`.
- **SuperTuxKart 1.4 runs**, the twenty-fifth title: `eglSwapBuffers #25,080` in 240 s behind a non-null `ANativeWindow(1280x720)` (`tmp/art64/stk-x2.log`), with no crash line. It is the SDL2 shape the runtime already drives, and its whole 5,118-file data tree is inside the APK, so it needs no user files. It is also the title that caught the null GLES advertising a capability and then answering something else: `GL_VERSION` said `OpenGL ES 3.2` while `GL_MAJOR_VERSION`/`GL_MINOR_VERSION` fell through to 0, so Irrlicht logged `OpenGL version: 0.0` and quit with `OpenGL: OpenGL version is too old!` after ~1,100 frames; and `glMapBufferRange` returned NULL, so its mesh uploader wrote through the pointer and faulted at address 0x8 (`str w10, [x21, #8]` in `SP::SPMeshBuffer::uploadGLMesh`). The double now answers 3 and 2, matching the string it claims, and hands out writable scratch storage of the mapped length as GL ES 3.0 §2.10 requires; `tests/smoke/mockgl_test.c` checks both.
- **SuperTux 0.6.3.23 runs**, the twenty-fourth title: `eglSwapBuffers #2,940` in 150 s behind a non-null `ANativeWindow(1280x720)` (`tmp/art64/st-t.log`), with no crash line. Its startup had been dying at `FL_FindLocale+0x7c` with a null fault address, and the register dump the reporter prints is what named the cause: bionic declares `extern const char* _ctype_` — a *pointer* to the 257-byte table — and the runtime was exporting the array itself under that symbol, so the title read the table's first bytes (`0x2020202020202000`) as a table address. `src/bioniccompat.c` now exports `_ctype_`, `_tolower_tab_` and `_toupper_tab_` as pointer variables to the tables, which is the shape Android code is compiled against, and `tests/smoke/fake_bionic.c` asserts through the same declarations. `src/runner.c`'s crash reporter also prints x19–x28, which is what showed the GOT slot holding the right pointer while `x22` held the table's contents.
- **Sonic Robo Blast 2 2.2.13 and Cataclysm: DDA 0.I-1 run**, the twenty-second and twenty-third titles: `eglSwapBuffers #1,500` and `#1,140` in 90 s each, behind a non-null `ANativeWindow(1280x720)` (`tmp/art64/srb-i.log`, `tmp/art64/cdda-i.log`). Both are SDL2 titles that ship their own `libSDL2.so`; SDL's `HIDDeviceManager` native is now called in *every* loaded library that exports it, because the glue can exist twice and each copy keeps its own hidapi JavaVM (Cataclysm's `PLATFORM_hid_init+0x50` fault), and the AAudio shim answers API 26/27's two-pointer `AAudioStream_getTimestamp` shape that SDL2 calls — the 16-byte struct write had been running over the caller's stack canary (`libSDL2.so+0x3ba34`, `aaudio_DetectBrokenPlayState`).
- **A title's own crash handler no longer hides the fault.** `src/bioniccompat.c` intercepts `sigaction`/`signal` for SIGSEGV/SIGBUS/SIGILL/SIGFPE/SIGABRT, records the title's action, and keeps the runtime's reporter installed: the run prints the faulting pc, enclosing function and register file, then restores the title's handler and returns so the instruction re-fires into it as it would on a device. The `__stack_chk_fail` shim also names its caller. Measured on the titles that install handlers — SuperTux dies in `FL_FindLocale+0x7c` (`tmp/art64/st-h.log`), Cataclysm had `PLATFORM_hid_init+0x50`, SRB2's canary failure named SDL's aaudio line — instead of the old "died in its own handler".
- **Freeminer 5.17.0 runs**, the twenty-first title: `eglSwapBuffers #3120` in 120 s behind a non-null `ANativeWindow(1280x720)` (`tmp/art64/fm-a.log`). It is the second app that is a Java activity over an SDL2 engine, and it reaches frames through three additions made for that class, all by shape. `src/runner.c` now mirrors an APK's whole `assets/` tree into the app's external files directory when the APK ships one (and no `assets.zip`): SDL's Java glue and titles built on it (Cataclysm's `MainActivity`, SRB2's `SRB2Game`) copy those files in Java on first launch and then open them by path, so a runtime without bytecode has to do it — this is what moved Cataclysm: DDA from `Can't find data directory` to a real window, and it mirrors 7,964 files in one launch. `src/jnienv.c` answers a boolean permission probe (`checkPermission(String)Z`, SRB2's pre-storage check) as granted by shape, since this runtime has no Android permission model and its process owns the data directories it is given. `src/bioniccompat.c` gains bionic's wide `wcslcpy`/`wcslcat` and a `setlocale` that answers `C.UTF-8` for every category instead of a host NULL. Measured refusals in the same pass, each with its own log: OpenJazz reaches its path list and stops on `Unable to find game data files` (Jazz Jackrabbit data not in the APK, `oj-g.log`); SuperTux 0.6.3, with its data supplied, dies in FLTK's `FL_FindLocale+0x7c` before any EGL call (`st-g.log`); Cataclysm: DDA opened a window and a GLES2 context, set `eglSwapInterval 1`, then died in its own handler before the first swap (`cdda-d.log`), and SRB2 unpacked its IWAD and presented a few frames before crashing in its own renderer — both were unblocked later in this pass, in the bullets above. The APK Store pins Freeminer (`138,920,538` bytes, `b4ec7725…`).
- **Luanti 5.18 runs**, taking the corpus to **twenty running titles**. Its engine presented `eglSwapBuffers #1,920` in 40 s behind `eglCreateWindowSurface … native=ANativeWindow(1280x720)` (`tmp/art64/lua-t.log`; `tmp/art64/lua-p.log` is the 30 s run that also logs the asset install). Two Java-side steps were missing, and both are now runtime code by shape rather than per-package fixes. (1) `src/sdlrun.c` plays `org.libsdl.app.HIDDeviceManager`: it defines the class and calls the library's exported `HIDDeviceRegisterCallback` with an instance before `SDL_main`, which is the only thing that fills the `g_JVM` SDL's bundled hidapi attaches with — without it `PLATFORM_hid_init` called `AttachCurrentThread` on a null JavaVM and the run died at `libluanti.so+0x100e694` with `x0 0x0`. (2) `src/runner.c` installs an APK's first-run data archive: when the APK carries `assets/assets.zip` (Luanti's whole `builtin/`, `client/shaders/` and `fonts/` tree), it is unpacked once into the app's data directory with an `.androidrt-assets-ok` marker, because the app's own Java does that before starting SDL. Before (2) the engine stopped with `Failed to find a valid font` and no EGL call. The APK Store pins the F-Droid build (`luanti` 43,630,259 bytes `56789725…`), and `docs/ANDROID.md`'s corpus table lists it. Pixels still go to the host's null GLES.
- SDL2 games now start, instead of being refused as "Java bytecode, nothing to start". An SDL2 APK's launcher extends `org.libsdl.app.SDLActivity`, whose Java `onCreate` is the only caller of the game's `SDL_main`; the runtime plays that Java side itself (`src/sdlrun.c`): it defines `SDLActivity` with the methods SDL asks back for (`getNativeSurface` answers the window's `Surface`, `getContext` the activity, `getDisplayDPI` the panel's metrics), calls SDL's audio/controller `nativeSetupJNI`s and the surface natives in `SDLActivity`'s order, hands SDL the screen size before `SDL_main`, runs `SDL_main` on its own thread and feeds keys as `onNativeKeyDown`/`onNativeKeyUp`. `src/launchkind.c` classifies the activity as a fourth kind from the same DEX walk that finds NativeActivity and GameActivity. Proved by **Aerofoil 1.1.2**: SDL2 initialised, a non-null `ANativeWindow` at 1280×720, **1,140 `eglSwapBuffers` in 40 s** into the host's null GLES, no panic (the same run's mock GPU counted 1,181 swaps); Julius 1.8.0 now reaches its own data-import code the same way but carries no game data here, so it is not counted as running. The Store's Aerofoil entry now carries the verified download (`sha256 69ef74fb…`, 30,725,813 bytes). Host test: `tests/smoke/sdlapp_test.c` drives the real driver against a fake SDL2 glue (`fake_sdl2app.c`), which records the call order, asks Java for the Surface the way SDL's window code does, and checks that `SDL_main` only runs through `nativeRunMain`.
- A run that dies from a title's own code now says where. The loader installs handlers for `SIGSEGV`/`SIGBUS`/`SIGILL`/`SIGFPE`/`SIGABRT` that print one line — `[androidrt] crash: signal 11 at pc 0x… (libluanti.so+0x100e694), lr 0x… (libluanti.so+0x100e678), fault address (nil)` — resolving pc and lr to a loaded game library and offset through the loader's own module list (`apak_ldDescribeAddr` in `src/bionicld.c`) instead of leaving the log at the emulator's `uncaught target signal 11`. The line resolves to the nearest named function, not only an offset — `libluanti.so+0x100e694 in PLATFORM_hid_init+0x54` — and it also prints `x0`..`x2`, `x8` and `x29`, which is how the Luanti fault was pinned to SDL2's HIDAPI Android backend calling through a null cached `JavaVM` (`x0 0x0`, `blr x8` after `ldr x8,[x0]`/`ldr x8,[x8,#0x20]` = JavaVM slot 4, `AttachCurrentThread`) before any `egl*` call. `ANDROIDPAK_EGL_TRACE=1` likewise logs every `eglGetProcAddress` name the present layer answers with null.
- A Java activity can be a shell over its own native engine instead of a refusal. The DEX walk sees classes only, so an APK whose manifest names its own Java activity used to be refused even when its library carried SDL2 itself: Luanti's `net.minetest.minetest.MainActivity` is plain Java and `libluanti.so` exports SDL's `nativeRunMain` and `main`. `src/launchkind.c` gains `apak_launchKindResolve` (Java-only activity + a library exporting `SDL_main` or `Java_org_libsdl_app_SDLActivity_nativeRunMain` = SDL2; never overrides NativeActivity/GameActivity) and the runner probes the main library before refusing. Measured: Luanti is no longer refused; SDL's `nativeRunMain` starts its `main`, the engine runs `initializePaths` and asks its activity for `getUserDataPath`/`getCachePath`/`getDisplayWidth`/`getDisplayHeight`/`getDensity`, and `src/jnienv.c`'s phantom answers now answer those by shape (the runtime's real data/cache/external directory; the panel size; dpi/160) instead of null and zero, which used to abort it on its own `!path_cache.empty()` assertion. At that point it still died in its own graphics init without an `eglCreateWindowSurface` and was **not** counted as running; the two Java-side steps that closed that are in the Luanti bullet above. `tests/smoke/launchkind_test.c` covers the rule and `run-smoke.sh` asserts it. The NetHack family is where the rule stops: `libnethack.so` (3.6.6-2 and 5.0 r13) exports only `Java_com_tbd_forkfront_NetHackIO_RunNetHack`/`…SaveNetHackState`, contains no `ANativeWindow`/`egl*`/`SDL_*` symbol, and ForkFront draws in Java; Slash'EM 2.6.6 ships only a 32-bit `libslex.so`. All three still refuse by name, with those measurements recorded in `docs/ANDROID.md`.
- Two more native titles run, taking the corpus to **nineteen running titles**. **FlappyBird v1.9.2** (VadimBoev's 94 KB C game, `android.app.NativeActivity`, no game data, no Java) presented `eglSwapBuffers #596340` in 25 s, and **OpenSweeper build 24** (minesweeper on raylib 6, a `NativeActivity` subclass) presented `#2220` in 40 s on `onNativeWindowRedrawNeeded`; both opened `eglCreateWindowSurface … native=ANativeWindow(1280x720)`, reported `undefined symbols: 0` and did not panic. The APK Store's catalogue pins both (`flappybird` 94,087 bytes `c7ba740a…`, `opensweeper` 710,038 bytes `fc10852b…`), and `docs/ANDROID.md`'s corpus table lists them.
- SDL2 can open its own `aaudio` driver on this runtime. Modern SDL2's Java audio backend is unreachable without bytecode, but its native `aaudio` driver only needs `libaaudio.so` — and refused to open with `Couldn't load AAUDIO function AAudioStream_read`, because the driver resolves every entry point at open time and this shim had no read. `src/aaudiosim.c` exports it now, answering `AAUDIO_ERROR_UNIMPLEMENTED` for a real capture request instead of pretending to record; measured with OpenJazz 20260301 (`SDL_AUDIODRIVER=aaudio`), which now gets past audio initialisation, and covered in `tests/smoke/aaudio_test.c`. What SDL asks for next is Java's audio-device list (`SDLAudioManager.getAudioOutputDevices()[I`), which still answers `null` — recorded, with SuperTux and Prehistorik 2 (python-for-android), in the docs' "Candidates this pass that did not reach frames" table, each with the log line that stopped it.
- The smoke suite can now be shown to fail, not just to pass: three minimal breaks were made in the runtime one at a time and each one turned it red with exit 1 — withholding `DT_RELR` enumeration in `src/elfdyn.c` (`FAIL: relocations of libc.so.6: 147 vs readelf 1214`, plus the NDK-stub games dying with exit 139), returning `ident + 1` from `ALooper_pollOnce` in `src/looper.c` (the probe's `FAIL: pollAll reports LOOPER_ID_INPUT with the attached data`, then `FAIL: looper + input queue contract (exit 1, wanted 0)`), and handing EGL the NULL fbdev description again in `src/eglpresent.c` (mock `native=null ((nil))`, then `FAIL: native backend hands EGL the title's own window` and `FAIL: and never a null native window`). Each revert returned 290 passed / 0 failed / 0 skipped / exit 0. The looper/input group gained a case from this: `the looper/input probe ran every assertion` pins that the probe reached the end of its checks rather than dying early.
- A skipped case is no longer a pass: `skip()` counts, the summary prints the count, and any skip exits **2** with `INCOMPLETE: … the suite is not green` (a failing case exits 1). The Windows-only subset now exits 2 as well instead of 0 — measured with `ANDROIDRT_SMOKE_WSL=no` (59 passed, 0 failed, 1 skipped, exit 2) and with a distribution that has no toolchain (`ANDROIDRT_SMOKE_WSL=NotADistro`, same counts, exit 2).

### Fixed

- **A port that runs out of memory now gets JukaHub's caches back instead of having its pages swapped out from under it.** Reported 2026-12-02 (JH-K7NKHB): Streets of Rage 4 on a TrimUI Smart Pro ran 6m6.5s and the hub's log held 29 MB free two minutes in, `wake: JukaHub was stopped` eight times (the longest 1m17s, the UI thread's gap 1m44s), and the card's 3.8 GB swap file took pages back at 27 MB/s. JukaHub's caches were freed only when the hand-over found the room short — Auto keeps a 260 MB floor and 572 MB were free at the start — so the hub kept them; the parked loop read the level (the monitor's `Pressure: Critical`) and acted on none. The parked loop now checks the level every ten ticks as the drawing loop does (`player/adaptive.go`'s `pressureTick`), a Critical level clears JukaHub's render caches for the port and a Warning level gives back what the hub can without drawing over it (`evictUnderGameNow`, `EvictCachesForPressure`); an open game assistant or a ringing alarm keeps its text and shapes but gives back the rest at Critical, and no GC or redraw runs under a game. The first stop is the kernel's, before the next parked tick can run — what this keeps from being long is the next ones (the report's 17 s, 3 s and 1m17 s). The freeze card after a launch no longer claims "the game was unaffected": it says the port kept the screen (`player/prelaunch.go`). This trims the hub's share rather than curing it: the port still runs beside the hub's own heap and code, and only the OldBits hand-off (`player/oldbits_handoff.go`) gives a game the whole machine — a port has no Hub quit watcher, and JukaHub's own in-game menu and Select + Start are what end one, which a hand-off that closed JukaHub would lose. The freed heap leaves the hub's resident figure on a goroutine (`go debug.FreeOSMemory()`), an open game assistant or a ringing alarm keeps its text and shapes (nothing is cleared while the hub draws over a paused game), and the freeze card after a launch now says the port kept the screen and that the hub gives its caches back when the room is short (`player/prelaunch.go`). `player/adaptive_test.go` pins the levels and the branch, `player/prelaunch_test.go` the card. Not checked on a device: no card with PortMaster was attached here.
- **An OldBits game whose launcher on the card was written by an older JukaHub now asks OldBits Hub for its launch ticket first, as the Hub's own menu does.** Reported 2026-12-03 (JH-UHTUGD: OldBits - Disney's Extreme Skate Adventure ended after 700 ms with exit status 1 and the game's own `#5532`; JH-59P4SK reported the same code for Futurama). Both launchers on the card were written the night before by an older JukaHub and carry no ticket step (602 and 618 bytes, just the Hub's folders and the game's own script), while this build writes one into every launcher it writes (`hubPrep`). The hand-off script that owns an OldBits game's start now asks the Hub for a fresh ticket when the launcher on the card has no step for it, after JukaHub has gone and before the game starts; a launcher this build wrote is left to ask for its own, and a card without the Hub is left alone. The step runs with the Hub's three folders exported (`LBHUB_ROOT`, `LBHUB_MENU`, `LB_HUBD`), as the Hub's own menu passes them, so `--sx-run` finds the game the same way, and a prep that fails now says so in the launch log instead of a ticket step that looks done (`hubPrep`'s two lines). Backend: `player/oldbits_handoff.go` (`oldBitsHandoffTicketSpec`, `oldBitsHubFolders`), `player/hakux_handoff.go` (`hakuxHandoffSpec.Ticket`, the hand-off script's ticket step, `handoffTicketTimeout`); `player/oldbits_handoff_test.go` and `player/hakux_handoff_test.go` pin the stale launcher, its folders, the failure line, the current one, and the card without the Hub. Not checked on a device: no card with OldBits Hub was attached here.
- **A launch report from an OldBits hand-off now names the command its script started, instead of "JukaHub did not get as far as a command".** Reported 2026-12-03 (JH-59P4SK): the report said JukaHub did not get as far as a command twice, while the same report's port log held `# command: /bin/sh -- /mnt/SDCARD/Ports/OldBits/OldBits - Futurama.sh`. The hand-off note now keeps the command `hakuxHandoffStart` builds (`Command`: the program, then its arguments), and `hakuxHandoffDiagnose` puts it on the launch record with the folder it ran in — program first, as every other launch records it — so the Command section names what ran and where instead of that line. Backend: `player/hakux_handoff.go`; `player/hakux_handoff_test.go` pins the note round trip, the record's command and folder, and that the report no longer says that. Not checked on a device.
- **Voice calls no longer feed back when two people have their microphones on: the call microphone sends the voice band only, without this device's own speaker, the background or a feedback howl.** Juka, 2026-12-02: "in voice chat...improve sound...right now when two people have mics on...there is feedback...filter for human frequencies when possible". Each handheld's microphone heard its own speaker, so the other person's voice went back to them, their microphone heard it again and the sound went round; the automatic gain added on 2026-12-01 made it worse (it lifts a quiet handheld microphone up to 6×, the speaker's sound with it) and the voice gate let it through. A model of two handhelds in a call reproduced it: one's own voice came back at 0 dB, and sound kept circulating at −5 dBFS after both stopped. New `player/chatvoice_clean.go` cleans every 20 ms microphone frame before the gain: a voice band filter (100 Hz–7 kHz, fourth-order high-pass and second-order low-pass), echo suppression keyed on what this device's speaker played (playback puts each frame on a sample timeline where the device will play it, the pump puts the microphone's samples on the same timeline as they arrive, and the cleaner finds the speaker's delay, 0–470 ms, by coherence at 48 delays, learns per frequency how loud the speaker comes back, takes four times that out and turns a hop the echo alone explains down 20 dB more; until the delay is found it takes out whatever the speaker played anywhere in that range, and with headphones it learns that nothing comes back and leaves both directions open), stationary noise suppression (up to 14 dB, decision-directed so it does not warble) and feedback-tone notches (a tone 15 dB over its neighbours for 250 ms is cut 26 dB for 3 s). It works in 10 ms hops, one 512-point FFT each way, and adds 10 ms of delay. In the model the echo comes out 40–46 dB down while only the other side talks (20–30 dB in the first three seconds, while it learns) and 24–36 dB while both talk; your own voice keeps its level on its own and loses 4–8 dB while the other side talks over a speaker louder than you; with headphones it is untouched (−0.3 dB); two handhelds in a call send nothing back after the first two seconds; a 2.3 kHz howl is caught in 250 ms. The Go file was checked line by line against the model (equal to 1e-16 over a 10 s call) and end to end with SDL-like playback and arecord-like capture timing (delay found at 60 and 160 ms, 26–27 dB). The log says `voice: the microphone hears the speaker N ms later; that echo is taken out` and, when the call ends, what the cleaning found; `JUKAHUB_VOICE_CLEAN=0` turns it off to compare. Static checks only; not yet run on a handheld.
- **A game that starves JukaHub no longer makes it think Wi-Fi went away.** Reported 2026-12-02 (JH-Q8HYQ4): a quick network report from a TrimUI Smart Pro taken after StreetsOfRage4 ran showed `wake: JukaHub was stopped for 17s (the system kept running)` beside `WARN wifi: wpa_supplicant is not answering on wlan0 34 s after the wake — the firmware has not started it again`, and `wifi: keeper: online` only when that minute ran out. The wake watcher treated every stopped process as a device sleep, but only a sleep has the firmware turn the radio off: during the port JukaHub was swapped out under memory pressure (29 MB available), the supplicant was running, and its 2 s STATUS read timed out while the app itself was starved. Each stall therefore opened a false reconnect window (IsOnline false, Chat "Reconnecting…", requests held), started the post-wake radio watcher — which reported the healthy supplicant as missing and made the keeper stand aside for a minute — and cancelled the Juka request in flight although its connection was fine. `wakeEvent.Suspend` (the boot-time/monotonic comparison already used by `bootlock.go`) now decides: a real suspend opens the reconnect window and runs the radio watcher and the Juka cancel; a stopped process only asks the connectivity probe for a fresh answer and leaves the radio, its pooled connections and the keeper alone. Backend: `player/wake_resume.go` (`wakeNotice`), `player/netmon.go` (`netWakeNoted`), `player/wifi_resume.go`; new `player/wake_network_test.go` pins that a stall opens no window, starts no radio watcher and still nudges the probe, and that a sleep still opens the window and starts the watcher. Not checked: the port on a handheld — the fix is read from the report's own log and no game was run here.
- **A slow start after the device-key upgrade no longer repeats on every boot.** The SEC-8 migration that reseals old built-in-key values swept every JSON store under the data folder *and the working directory* on every launch, up to 400 files, even after nothing was left to migrate. On the Smart Pro this could sit in the startup line as `config=+3983ms` (the normal config phase is 3–5 ms), because the sweep ran before the `config` mark. The sweep now checks the data folder's tree plus only the top-level user stores (not the app's package, theme and browser trees), is recorded for the active key fingerprint in `.secretstore-migrated` in the data folder, skipped on later starts, and gets its own `secrets` timing mark; the config file itself is still checked on every start. The first upgraded start still pays the one-time sweep. A sweep that hits the file limit, an oversized store or a read/write error is not marked finished. Backend: `player/secretstore.go`, `player/main.go`; `player/secretstore_test.go` checks the per-key marker and the direct-only store pass, and the existing config/store migration tests still run the full path.
- **3D ports now get their OpenGL ES driver in the launch, so a port that closed before its first frame can start.** JukaHub ran gl4es ports with the environment their own libgl step expects, but only sourced PortMaster's libgl file through a path that could fail, so a launch that could not source it started the game without a GPU and the port died at its first image — the card read it as "graphics did not start", and the port closed on its own (JH-3FW283: Just Kiss Him Already closed after ~15 s, exit status 0, "Its graphics did not start — The game could not open the screen or start OpenGL ES"). The launch now sets `LIBGL_FB`, `SDL_VIDEO_GL_DRIVER` and `SDL_VIDEO_EGL_DRIVER` for a port script whose libgl step asks for OpenGL ES (`portScriptUsesGl4es`, `portGl4esEnvFor`, `portGl4esLaunch`, `portGl4esOverlay`), with a note in the port's launch log; the script's own exports then point at the port's `gl4es` folder, and a port can override the driver through `data/ports.env`. Not checked: a real gl4es port on a handheld.
- **OldBits launches skip the intro video and start the game directly, and the intro player no longer shows up as a game.** JukaHub listed the Hub's own intro player (its "lbintro" ELF, copied into "<games>/intro" beside the games) as a tile called "Intro" under Games → OldBits, and launching a game ran the Hub's per-game launcher, which plays the intro video before starting the game — on some devices that intro then failed and the game never loaded. The scan now skips the intro helper, and every launch sets the Hub's own `LB_NO_INTRO=1` switch, so the launcher's lbintro step prints "skipped" and the game starts straight away. Game tiles are also named from the installed Hub's catalogue (`assets/catalog_snapshot.json`'s `install.launcher_name`, e.g. "gh" → "Guitar Hero") instead of a folder or launcher `.sh` file. Backend: `player/oldbits_games.go` (`oldBitsIsIntroHelper`, `oldBitsCatalogTitles`, `oldBitsLauncherScript`), with `oldbits_games_test.go` covering the intro skip, catalogue naming and `LB_NO_INTRO=1`. Not checked: a real OldBits game on a handheld.
- **OldBits game tiles now read a camelCase folder name as a name.** `oldBitsGameTitle` only split on `_`, `-` and `.`, so a Hub folder named `NinjaGaidenBlack` showed up as one run-together word on its tile, while `ninja_gaiden_black` read correctly. The title splitter now also breaks a capital that follows a lower-case letter or digit and the last capital of a run followed by a lower-case one (`HTTPRequest` → `HTTP Request`), so acronyms such as `GTA3` stay one word. Backend: `player/oldbits_games.go` (`oldBitsGameTitle`, new `oldBitsSplitCamel`); `oldbits_games_test.go` adds the `NinjaGaidenBlack` and `HTTPRequest` cases. Not checked: a real OldBits game folder on a handheld.
- **NextUI paks are unpacked into the right app, which two kinds of real Pak Store release were not.** Checked against the release archives the store itself downloads (13 of them, `.pak.zip` and `.pakz`, fetched from the storefront's own URLs and run through `pkgExtractZip` → `pkgAdaptPaks` → `pkgPublishApps`): two paks published nothing at all and one published two apps. **A `.pakz` is a zip of the whole card tree**, and a pak built for several devices carries `Tools/h700/Name.pak` beside `Tools/tg5040/Name.pak`; the platform folder list was missing `h700`, `rgb30`, `my285` and `trimuismart`, so `CheatDownloaderOffline.pakz` had its h700 copy adapted as well as its tg5040 one, and both were copied to the same `Apps/Cheat Downloader Offline.pak` — the second silently replacing the first, which could have left another device's binaries in Apps. The list now names every platform the storefront offers, `tg3040` counts as the Brick's `tg5040`, and any folder under `Tools/` that is not this device's platform is left alone even when the name is newer than the list. **A pak zipped with its own files at the top and no `pak.json`** (`Boombrick-PakStore.zip`, `SideB-1.2.2-nextui.zip`) was not recognised as a pak at all: `pkgAdaptPaks` required `pak.json` before it would wrap the package folder itself, so the install stood but nothing appeared in Apps and Run had nothing to start. The launcher script is what makes the folder a pak now; a root `pak.json` that names only other platforms still stops the walk. **Two paks of one package could also overwrite each other** in Apps: `pkgPublishApps` now copies each app name once. Backend: `player/pkgpak.go` (`pkgPakPlatforms`, `pkgPakPlatformDir`, the root and `Tools/` rules), `player/pkgapps.go`; `pkgpak_test.go` gains `TestPkgAdaptPaksRootLevelPakWithoutManifest` (the Boombrick/SideB shape, through publishing) and `TestPkgExtractPakzPublishesThisPlatformOnly` (a real `.pakz` tree: h700, tg5050 and tg5040 copies plus `Tools/tg5040/.media` artwork, unpacked from a zip and published as exactly one app carrying the tg5040 script). The defects were measured on the archives before the fix: that sweep published nothing for `Boombrick-PakStore.zip` and `SideB-1.2.2-nextui.zip`, and adapted and copied both the h700 and the tg5040 copy of `CheatDownloaderOffline.pakz`. After the fix the same sweep unpacked all 13 archives and published exactly one app from each, each carrying the wrapper, `launch.pak.sh` and `config.json`. Not checked: a handheld — none of these paks has been installed or run on a device, and exec bits could not be checked on this Windows host.
- **Vulkan games now get a dispatch bridge, and a host run proves a real swapchain, acquire and present.** PLAN Part B2. `src/vulkanbridge.c` installs the game-facing `vkGetInstanceProcAddr`/`vkGetDeviceProcAddr`, `vkCreateInstance`, instance-extension enumeration, `vkCreateAndroidSurfaceKHR`/`vkDestroySurfaceKHR` and the swapchain entry points through the bionic loader's override table. It advertises `VK_KHR_android_surface` only when it can serve it: with `ANDROIDPAK_VULKAN_HEADLESS=1` and a loader exporting `VK_EXT_headless_surface`, an Android surface becomes a real `VkHeadlessSurfaceEXT` and the game's real swapchain, acquire and present run on the host's WSI (lavapipe — a harness that presents to nothing). The same game without that path gets `VK_ERROR_EXTENSION_NOT_PRESENT` from `vkCreateAndroidSurfaceKHR`, no `android_surface` advertisement, and a report of 0 surfaces/0 swapchains/0 presents/1 refusal: the EGLImage screen bridge is Part B3 and is not claimed. `apak_vkBridgeReport()` prints `[androidrt][vulkan] dispatch: N asked, M resolved, K unavailable; bridge: …` and the names the game asked for. Host proof: the smoke game runs the full lifecycle against Ubuntu's real loader + lavapipe (headless surface, swapchain, one acquired image, one present), while the fake loader exercises the refusal; Ubuntu 24.04 suite **422 passed, 0 failed, 0 skipped**, Vulkan section 117 assertions (including a fake host that lists `VK_KHR_android_surface` itself: the bridge strips it when it cannot serve a surface). Not checked: a Smart Pro run — B1/B3 still need the device, and this host's llvmpipe refused a dma-buf import (`EGL_BAD_PARAMETER`), so the screen path has no host-positive test.
- **Vulkan games now get the missing-symbol policy their log promised, and the probe measures a loader.** `apak_ldConfigure()` copied `ANDROIDPAK_MISSING` before the Vulkan block in `runner.c` set it to `zero`, so a Vulkan library with an absent import logged `ANDROIDPAK_MISSING=zero` and then trapped on its first call; the policy is now copied after the binding, and the automatic zero applies only while `ANDROIDPAK_MISSING` is unset, so an explicit `trap`/`strict` is never overridden. `vulkan-probe` opens `ANDROIDPAK_VULKAN_LIB` before printing its name, and no longer stops at "the file exists": it asks the loader for its API version, creates an instance and counts physical devices (hand-rolled Vulkan 1.0 structs, no libvulkan link), naming each `VkResult`. Host proof: a fake host `libvulkan.so.1` and an NDK-shaped game importing `libvulkan.so` (`tests/smoke/fake_vulkan.c`, `fake_vulkangame.c`) run, scan and probe in the suite — the Vulkan section's 96 assertions, Ubuntu 24.04 suite **401 passed, 0 failed, 0 skipped** — and the same game against Ubuntu's real Mesa loader with the lavapipe ICD created an instance and counted 1 device (`tmp/vulkan-real.log`, `tmp/vulkan-probe-real.log`). `vulkan-probe` was built but never packaged; `build-tsp.sh` and `build-runtimes.sh` now ship and validate it. The probe answers with one state — no loader, no `vkCreateInstance`, create failed, `VK_SUCCESS` with a NULL instance, no device enumeration, enumeration failed, zero devices, or ready — and gives the “try a Vulkan game”/EGLImage advice only when an instance and a device really came up; a loader without `vkEnumeratePhysicalDevices` is named as such instead of being reported through an invented `VkResult`. The EGL half asks the questions separately and once each: client extensions on `EGL_NO_DISPLAY`, the initialized display's extensions, and `eglCreateImageKHR` by direct export or through `eglGetProcAddress` (Mesa's libEGL answers only the latter, which a dlsym-only probe reported as unsupported). Answers are whole-token matches (`EGL_KHR_image_base` is not `EGL_KHR_image`; `EGL_EXT_image_dma_buf_import_extra` is not the dma-buf extension), and the verdict is two-sided: it also reads the physical device's export extensions with `vkEnumerateDeviceExtensionProperties` and calls the bridge feasible only when EGL imports a dma-buf **and** the device lists `VK_EXT_external_memory_dma_buf` with `VK_KHR_external_memory_fd`. An EGL-only match, a pixmap-only EGL, an unreadable device list and a failed EGL read each get their own line; `VK_ANDROID_external_memory_android_hardware_buffer` is noted as unusable because no AHardwareBuffer JNI exists. The first real run found a silent hole: Mesa lists more device extensions than the probe's original 128-entry array, the second query answered `VK_INCOMPLETE`, and the probe returned without a line while still marking the list known, so a device that can export looked like EGL-only. The array is 1024 entries, a partial answer is accepted (extensions are added between calls), and any other failure prints the `VkResult` and leaves the verdict unknown. The library is opened through the present layer's own search (`src/eglpath.c`: firmware paths, then `apak_gpuFirmwareEgl`/`apak_gpuLibraryEgl`, with a failed `ANDROIDPAK_EGL_LIB` final), so the probe measures the EGL a game run loads. On Ubuntu 24.04 the probe reports Mesa's client string (no `EGL_KHR_image`), the display's `EGL_KHR_image_base` + `EGL_EXT_image_dma_buf_import`, `eglCreateImageKHR: via eglGetProcAddress`, the lavapipe device's `VK_KHR_external_memory`, `VK_KHR_external_memory_fd` and `VK_EXT_external_memory_dma_buf`, and `EGLImage bridge feasible: dma-buf import path`. The unreachable ProcAddr/report shim is gone: two audits called ~100 dead lines in the shipped runner a risk, so `src/vulkan.c` now ships only the binding, and the interception is written with the present path it has to serve (Part B). The binding now lives in `src/vulkan.c:apak_vulkanPrepare()` (declared in the new `src/vulkan.h`): it binds the virtual `libvulkan.so` through `apak_ldSetHostLib`, and an `ANDROIDPAK_VULKAN_LIB` that does not load is final — the virtual is parked as unavailable (`bionicld.c` records a NULL host handle), so a game's Vulkan imports stay undefined by name instead of silently binding the host's default `libvulkan.so.1`; the suite asserts that on a host that has one, and that the failed override does not switch the missing-symbol policy. `loader --scan` calls the same prepare (with `applyPolicy=0`, since it runs no game), so a scan and a run agree on `ANDROIDPAK_VULKAN_LIB`, including the failed-override tombstone. Backend: `player/androidrt/src/vulkan.c`, `src/vulkan.h`, `src/runner.c`, `src/bionicld.c`, `src/eglpath.c`, `src/eglhost.h`, `src/surface.c`, `src/vulkan_probe.c`, `tests/smoke/fake_vulkan.c`, `tests/smoke/mock_gpu.c`, `tests/smoke/run-smoke.sh`, `player/native/build-runtimes.sh`. Not checked: a Smart Pro run of the probe — its firmware loader, EGL image extensions and present path remain unmeasured there; the PS2 path's records suggest a Vulkan 1.0 firmware loader plus a staged Vulkan 1.1 loader, which the probe's documented commands now target, and no Vulkan surface or frame was presented (Part B).
- **An update records what it replaced even when the running build has no release stamp.** `uhistNoteSwap` read the replaced build from `release-info.json` beside the program alone. An installation that never wrote one — a card image copied over the program, a build unpacked by hand — recorded no `FromTag`, so Version history could not name what a swap replaced, and a forced step back could not put the newer build on the not-offered list: the update check would have offered it again at the next start and quietly undone the choice. The patch state's `InstalledReleaseTag`/`InstalledReleaseAt` (the same fallback `installedReleaseTime` already uses) is now the second source, in `player/uhist.go`. Checked: `player/forceversion_swap_test.go` drives a forced older-version install from a release zip through the real staging, journal, swap script and journal commit, with no stamp beside the fake program, and asserts the replaced build is skipped afterwards while a later release is still offered. Not checked: a forced install on a handheld.

- **Any published release can be installed, older or newer, and a step back sticks.** Patch → Updates has **Install a specific version…**: it asks GitHub for the app releases that carry this device's archive (drafts, the rolling emulator releases and builds for another platform are left out), lists them newest first with the installed one, the newer ones and the older ones marked, and installs the chosen one after the usual hold-to-confirm. The install is the ordinary one — battery gate, free-space check, signed manifest and checksum, staging, journal, detached swap and restart — with only the newer-than comparison skipped (`forceInstallJukaHubRelease`, `player/forceversion.go`). That comparison is why there was no way back: an update only ever goes forward, and Version history only restores what the card kept, so a device on a wrong or a bad build could not reach an older release at all, and one whose release the updater refused to re-offer could not reinstall it either. What keeps the choice is the record the swap leaves: it runs with its own reason (`uhistReasonForce`) and the next start keeps the build it replaced off the offer list, the rule a rollback already follows, so the update check, the day-out install and the update cache cannot quietly put the newer build back while a release published after it is still offered (`uhistSwapCommitted`, `uhistForceSkipTag`, `player/uhist.go`). The picker re-reads the chosen release by tag at install time for current digests and falls back to the entry the list showed when GitHub's hourly lookups are gone (`forceInstallReleaseByTag`); a failed lookup shows its reason in the sheet instead of an empty list. Backend: `upchSheetReleases` and its rows in `player/upch_ui.go`, `opApplyStagedSwap` carrying the reason in `player/patch_swap.go`, battery gate and download through `StageJukaHubUpdate`. Tests: `player/forceversion_test.go` (newest first, drafts/emulator tags/other platforms dropped, a release without an asset list kept, the skip written only when the install goes back and cleared when it goes forward). Not checked: a forced install on a handheld or on Windows, and a press on the new row.

- **A staged update the card no longer holds stops blocking the update.** `patch/state.json` on this Windows install still named `JukaHub-20261017211513` as the staged release although `patch/staging/` had been empty since 2 November, and nothing ever re-checked that pair: the Updates page and the App row offered only **Apply staged update** (the *install* action that downloads the release again is the `else` branch of the same `if`), and pressing it answered "staged files are missing — check for updates again", so the release published since could not be installed at all — and with no update ever committed, Version history stayed empty and there was nothing to roll back to. The staged marker is now reconciled with the card at startup (`reconcileStagedUpdate`, `player/patch_swap.go`, called from `InitPatchModule`): a marker whose ready marker or staged binary is gone is dropped, the row goes back to **Install JukaHub update**, and the release is offered again. `OpApplyStagedSwap` drops it too when it finds the tree missing, so the dead end heals even before the next start. Backend: `stagedUpdateOnDisk`, `dropStaleStagedUpdate`, `player/update_stage_reconcile_test.go` (stale marker dropped, a complete tree kept, a binary without the ready marker not counted, another release's staging left alone). Not checked: a press on Updates on a device.
- **Emulator and core downloads fall back to one stream instead of failing.** The parallel Range download added with the core-update speed-up wrote every `200`-for-a-Range response at the segment's offset: a CDN, proxy or buildbot front end that ignores `Range` made the eight connections each write the whole archive at their own offsets, and the result failed its CRC32 as "core checksum mismatch" — the update was broken for that server, every time. It also failed outright when one connection in eight dropped, when a server cut a body short, and when a server refused the HEAD probe at all (a `405` ended the download that a plain GET would have finished). Now a `200` for a Range request, a wrong `Content-Range` length, a short segment, a refused HEAD or any failed segment ends the parallel attempt and the archive is fetched again in **one** stream with the file truncated to what that stream wrote — the transfer the download had before it was split — with the size the server stated checked at the end, so a truncated archive is never handed to the unzip. `player/emulatorupdates.go` (`probeDownloadSize`, `segmentedDownload`, `singleDownload`, `errRangeIgnored`, `errShortDownload`); `player/emulatorupdates_download_test.go` covers the split transfer, a Range-ignoring server, a truncated 206, a short one-stream body and a refused HEAD. Not checked: a core download from the real buildbot.
- **A failed Windows swap puts JukaHub back.** The generated `.bat` helper ended a failed copy with `exit /b 9` and nothing else, so on a desktop install — which has no `launch.sh` to restart the app — a failed update closed JukaHub and left nothing on screen while its journal waited for a next start the user had to find by hand. The failure path now starts the existing executable (the copies that failed were the new build's) before exiting, so the app comes back and the rollback runs. `player/autoupdate.go` (`writeSwapScriptFor`). Not checked: a real failed swap on Windows.
- **Community chat is set up again.** Chat said "Community chat isn't set up on this device" and every community message failed with "Not sent — community chat isn't set up on this device", because the shipped configs' Discord community token was re-encrypted in `7c8f279` with the device key of the machine that built the release (`ENC:device-ce99b165/…`), a key no handheld has; `crypto.go` deliberately refuses a device-keyed value from another device, so the token decrypted to nothing. `player/jukaconfig.json` and `player/trimui/jukaconfig.device.json` carry the built-in-key value again (`ENC:default-v3-enhanced/…`, the one every copy can open), and `discordCreds` (`chat.go`) now falls back to the token the build ships when a card already holds one encrypted on another device — the state a settings reset from the broken release leaves — so an existing install repairs itself without another reset. A channel the owner set themselves never gets that token. **Reset settings** also keeps the sign-ins that open on this device now (Groq and Discord keys, mail and cloud tokens, a boot lock phrase) instead of signing the owner out; Erase everything is the one that clears accounts, and a value encrypted on another device is still left behind. `player/recoverysettings.go` (`recoverySecretOpens`), `player/discord_community_test.go` checks both shipped tokens use the built-in key and open, the fallback, and what a reset keeps. Not checked: a live Discord connection (no account or network here). The token itself is not printed to the log.
- **A core build that needs desktop OpenGL is put back, not kept.** JH-ET64GD (Animal Crossing, Smart Pro on CrossMix): Dolphin's 2026-11-30 buildbot build got an OpenGL ES 3.2 context from RetroArch and then answered `GPU: OGL ERROR: Need OpenGL version 3.` — it is a desktop OpenGL build, and this GPU has none. JukaHub's Dolphin hook read that line as RetroArch's video driver failing, so it switched the driver and kept the build; the start was kept out of the core build's probation for the same reason, so nothing ever rolled it back and every launch ended on signal 11 after seven seconds. The core's own complaint is now the build's finding ("This core build needs desktop OpenGL"), the driver hook stands down for it, and the start stays on probation so the build before it comes back; the build's CRC32 is remembered as refused even when no probation watched it, so neither the Emulator updates pass nor the Dolphin setup fetches it again. `player/gamediag.go`, `player/dolphin_video.go`, with the report's own log in `player/dolphin_video_test.go`. Not checked on a handheld.
- **A Vulkan refusal is no longer called a desktop-OpenGL core.** The card for JH-KAZ2G3 (Gran Turismo 3 in ARMSX2) said, as certain, "This core build needs desktop OpenGL … The firmware's own build of this core draws with OpenGL ES: roll the core back", for a core that is Vulkan-only: RetroArch refuses a Vulkan context, and a newer OpenGL ES one, in the same words it refuses desktop OpenGL (`Cannot use HW context`), and the card never looked at which context the core had asked for. It reads the request now — on that line or the one just before it — and only a desktop OpenGL request gives that finding; ARMSX2's refusal leaves the PS2 renderer's own finding alone, with no rollback advice (which also stops a core build on probation from being put back over it). `player/gamediag.go`, with the Vulkan, OpenGL ES and desktop cases in `player/dolphin_video_test.go`. Not checked on a handheld.
- **A bug report no longer carries the Wi-Fi network's name.** The report that filed JH-N9PNBM still had `wifi: keeper: online on "ILOVETOFU43" with [ip]` in its log while its footer said names were removed. The scrubber now masks a network name in every shape the log prints it — quoted on a `wifi` or `hotspot` line (`online on "…"`, `joining saved "…"`, the hotspot's `starting "…"`), bare after `join of` and `save_config failed:`, and as an `ssid=`/`SSID:` value — as `[wifi]`, and masks IPv6 addresses as well as the IPv4 ones it already removed (`[ip]`; loopback and the reference DNS addresses stay, as before). `player/bugrepsend.go`, with cases in `player/bugrep_test.go`.
- **A quit is not a crash, on PS2 in particular.** Leaving Bust-A-Bloc through the in-game menu's Quit after 2m55s opened a **"Bust-A-Bloc didn't start"** card, logged `return fail (crashed while quitting (signal 11, SIGSEGV))` and wrote `saves: Bust-A-Bloc crashed after 2m55s with no new save`. The game had run fine: ARMSX2 probes `.retroarch/system/pcsx2/resources/patches.zip` before it boots the game, and its core dies of SIGSEGV while it shuts down. The probe now only counts as "the core never drew" while no later log line shows the game running (`Game changed:`, `PerfLog:`); a start JukaHub stopped reads as the player leaving rather than a failed launch, whatever signal its shutdown ended in, in the diagnosis card, the Verified return check and the save ledger. `player/ps2_video.go`, `player/gamediag.go`, `player/verified_observe.go`, `player/saveledger.go`, with `player/ps2_video_test.go` for the log reading. Not checked on a handheld.
- **Community & support scrolls past the fifth row.** On a short screen the hub's landing list is taller than its card, but D-pad down only moved the selection, so rows past the visible five were selected off-screen and could not be reached by scrolling. The list now keeps a window of measured rows and follows the cursor, the mouse wheel and L/R page it by rows, Home/End jump to either end, and a scrollbar shows the remaining entries; the footer is no longer clipped by the list's clip rect. `player/community.go`, with `TestCommunityHomeWindowFollowsCursor` and `TestCommunityHomePageMovesCursorWithWindow`. Not checked on a handheld.
- **Interface labels are measured at the width they are drawn.** The old I18N-1 note counted 289 direct `font.SizeUTF8` calls; the full sweep found 398 (289 through `font`, 109 through other receivers such as `medFont` and `small`) and moved 321 measurement sites to `measureUIText`, the translated, cached `measureText` path. A centred, right-aligned, wrapped or ellipsized label now lays out at its German/Spanish/Russian width instead of its English one, so a long translation is clipped with `…` at the right place and a centred one no longer sits off-centre. Of the 77 raw calls that remain, 71 are content that must draw exactly as written — web pages, the PDF viewer, the editor, chat, file names, lyrics, terminal and text-browser content, and the measurement helper — 48 marked `i18n-raw-content` and 23 in the web renderer's `webpage*.go` files; the other six are UI in the shared `community.go` (row hint, footer, QR label/message/"Saved locally"/footer), which still lay out at English width and are restated as I18N-1 rather than called done; `TestNoUnmarkedRawTextMeasurement` fails on a new unmarked call, and `TestTranslatedLabelMeasuresAndWrapsAtTranslatedWidth` checks that German `Settings` measures as `Einstellungen` and is ellipsized in a box that fits the English word. The raw content wrapper also clips through a new `ellipsizeRaw`, so a subtitle line that happens to be a catalogue key is no longer translated while it is shortened. Not checked on a handheld.
- Changing the canvas size no longer damages the design. `updateCanvasSize` read `parseInt` out of every element's `data-width`/`data-height`, and the auto-sized types (Text Browser, Search Results, Text Log) store `"auto"` there, so a size change wrote `NaN` into those elements' `data-x`/`data-y` — which the export then carried into the player. It also clamped a menu back to the place it was dropped instead of the new bottom edge, could push an element wider than the canvas to a negative position (off the visible area), and never queued an autosave, so picking Brick and reloading put the canvas back on the old preset. Auto-sized elements now keep the box they measure, the menu's recorded y follows the bottom edge, the clamp never goes below zero, and the resize saves like every other edit. A new case in `tests/web/builder.test.mjs` fails on the old code with `an auto-sized element's x became NaN`.
- Refusals in the scene bar are now said out loud. Renaming or duplicating a scene onto a name that already exists returned without a word, so the typed name was confirmed and quietly dropped; both now answer with a warning toast and leave the existing scene alone. Deleting the only scene used a blocking `alert()` in an editor whose other refusals are non-blocking toasts.
- Check design no longer calls a control corner-clipped when it is nowhere near a corner. The rule asked "within 32 px of any edge", so every control of a 24 px gutter design was flagged: the shipped project raised eight of these on its Tube, IPStream, LiveTV, Podcasts, Recordings, Tickers, Favorites and Games screens, naming a search field 72 px below the top edge. A box has to reach a corner in both directions now, and the advice reads "Keep controls 32 px clear of the four corners".
- The Podcasts hint (`Curated feeds load automatically…`) no longer runs through the top edge of the feed list: the list starts at y 164 instead of 148 and keeps its bottom edge where it was.
- No `window.prompt` or `window.confirm` is left on a builder path. One in-app dialog (`#askDialog`) answers both: labelled, `role="dialog"` with `aria-modal`, focus moved onto its field, Tab trapped like the other modals, Escape cancels, and closing returns focus to whatever opened it. Adding and editing a variable, renaming and duplicating a scene, editing an element's text, the dynamic-list command/variable fields, Clear All and Delete scene all go through it now, keeping their undo snapshot and toast text; a refused variable name is answered inside the dialog (`role="alert"`) instead of closing it.
- The D-pad order list is usable as a layer list. Each row's label is a button that selects that layer on the canvas (the label used to be a plain span), Arrow Up/Down on a row moves it, and a reorder keeps the keyboard on the row that moved — the list is rebuilt after every move, so the pressed button vanished and focus fell to `<body>`. A dropped or tapped component now says `Button added to Scene 1` through the toast live region instead of appearing silently.
- The search-results grid boxes show the size they commit: typing 99 columns used to clamp the layer to 8 while the box kept saying 99.
- The Inspector's geometry boxes (`X`, `Y`, `Width`, `Height`) commit a whole number inside the range the design check enforces, and show the number they committed. They used to copy whatever was in the box straight into `data-x`/`data-width` and the inline style: emptying `Width` left the attribute blank (the export then invented a size) while the layer kept drawing its old box, a `0` or a negative collapsed the layer under a canvas that still painted the old size, and none of it queued an autosave — an exact size typed in the Inspector was gone on reload.
- The four App Info font sizes clamp to the legible 8–96 px range and put the committed number back in the box. A `0` or a negative was written into `variables.fontSizes` while the canvas kept painting the fallback, so the handheld drew text the editor never showed.
- The variables list answers in toasts instead of stopping the page in a `confirm()`: adding, editing and deleting a variable now say so (the toast container is a live region, so it is announced too), and a delete still pushes the undo snapshot the toast names.
- Bring to Front / Send to Back no longer need a mouse. Shift+F10 or the Menu key opens the element menu for the focused element, moves the focus onto its first item, and Escape closes it back onto the element instead of dropping the focus on the body.
- The design check no longer opens with the keyboard behind it. `openValidationPanel` fell back to `[data-close-validate]` to place focus, and the first element in that dialog carrying that attribute is the backdrop `<div>`, which cannot take focus; on a design with nothing wrong (the common case) the dialog appeared with the focus still on the toolbar and Tab walked the page under an `aria-modal` overlay. Focus now lands on the first control the dialog owns.
- The AI assistant's Send buttons follow the composer text wherever it comes from. Dictation assigned the transcript straight into the textarea, which fires no `input` event, so the words appeared while Suggest and Generate stayed greyed out from the empty box they were disabled for; Clear had the mirror problem, leaving them enabled over an empty box. Both now go through one setter that syncs the buttons.
- Toasts stay up long enough to read. Every toast lived exactly three seconds, so a one-line "Exported" was fine while the sentence an import, a failed share or a rejected clipboard call produces vanished mid-read; the duration now scales with the message (~24 characters a second, clamped to 9 s).
- Two keyboard dead ends: closing the AI panel hid an ancestor of the focused element, which dropped the focus onto the body, so the next Tab started again from the top of the page — focus now returns to the AI toggle, the way closing the design check already returned to its own button; and the Inspector tabs, marked up as a real `role="tablist"` with `aria-controls` and `role="tabpanel"`, now answer Left/Right with a single Tab stop like the phone tab strip, instead of only being reachable one Tab at a time.
- The web builder installs offline and still updates. Its service worker precached `index.html`, `style.css` and the root scripts but none of `web/builder/*.js` — the 18 modules the page actually boots from — so the installed builder opened offline to an empty canvas, and its cache-first fetch answered every navigation from a fixed `jukahub-builder-v1` cache, which left a returning visitor on the HTML of the deploy that installed the worker (a deploy that leaves `sw.js` alone never re-installs it). It now precaches the whole boot set — `index.html`, the vendored font, `normalize-loader.js`, every script `index.html` names and every module `web/builder/main.js` imports — serves a navigation network-first with the cache as the offline fallback, and refreshes everything else in the background, so the next load has the deploy's copy. The test that already checked the manifest and the worker now fails if a script the page loads is missing from the precache; against the old `sw.js` it lists 19 loaded scripts and 17 imported modules that were never cached.
- The weekly race job raced less than its log said. Its `-run` list named two tests that no longer exist — `RunBounded` (the bounded install run) and `BrwWpeDownload` (the WPE browser, replaced by the tests around `BrowserFetchToDir`) — and `go test -run` reports nothing for a pattern that matches nothing, so the job stayed green while those entries selected no test at all. Both are gone; all 27 remaining alternatives name a test that exists, about 230 tests in total.
- The release build root no longer stalls in its first step. `build-root.sh create` debootstrapped from `http://snapshot.ubuntu.com/ubuntu/20250530T000000Z`, where every plain-HTTP request answers `301` to the HTTPS address; behind `E: Failed getting release file …/dists/focal/Release` at 5 m 58 s were wget's own retries per file, and the same snapshot over `https://` answers `200` in 2 s for that file. The bootstrap now uses the pinned snapshot over HTTPS only, each try is capped at 15 minutes rather than running unbounded, and the `.debs` land in a cache on the runner outside the root each try deletes, so a retry repacks what the failed try fetched instead of fetching all of it again; the job log names the try and its mirror before it goes quiet, so a slow snapshot no longer reads like a stalled one. The cap is 15 minutes because a cold snapshot fetch is slow, not dead: eight arm64 `.deb` files fetched one after another took 0.8–51 s each, six of them around 20 s, which is about 10 minutes for minbase's ~30 packages. Inside the root, apt's per-file read timeout is 30 s for the same reason.
- An Android game is no longer refused a launch it could fit. The AndroidPak pre-flight compared raw `MemAvailable` with staged + runtime + hub-reserve and stopped at the first shortfall, so Penguin Dash was refused 5 MiB short (328 MiB free against ~333 MiB) while the page cache alone held more than that. It now measures headroom the way every other start gate does (`MemAvailable` plus the swap credit, `player/memswap.go`) and asks `memFree` for the room before deciding (`player/memfree.go`: JukaHub's caches and idle helpers, then the kernel's page cache), refusing only what is still missing after that — and the refusal says it already tried, and now carries a memory suggestion (free memory, or turn on Extra memory (swap)) instead of the generic launcher advice.
- The smoke suite's Linux half now builds and runs on this machine, so `tests/smoke/run-smoke.sh` reports every case: **289 passed, 0 failed, 0 skipped, exit 0** instead of 59 cases and a skip line. Building it for the first time exposed three defects, each fixed at its cause: `src/vulkan.c` named `VkInstance`/`VkDevice` without any Vulkan header ever being included (it had never compiled on a host without `libvulkan-dev`; the two opaque handles are now declared when the header is absent), the present-layer assertions still encoded the old null-window behaviour (`present-native` demanded `native=null`; it now asserts `native=ANativeWindow(1280x720)` and that `native=null` is absent, and the fbdev cases state `MOCKGPU_FBDEV_SIZE` instead of having the mock infer geometry from bytes), and the relocation check compared readelf's "contains N entries" sums — which under-count a `DT_RELR` bitmap (glibc's libc.so.6: 179 versus the 1,214 relocations actually applied) — with the runtime's reader; it now compares against readelf's expanded rows. On Windows the script re-executes itself in the WSL distribution that has `cc`, `readelf` and `file` (default `Ubuntu-24.04`, `ANDROIDRT_SMOKE_WSL=<distro>` to choose) and reports that status; `ANDROIDRT_SMOKE_WSL=no` still runs the MinGW subset (59 passed, 0 failed), which is unchanged.

### Added

- Three more native titles run under the cross-built runtime and qemu, taking the corpus to **sixteen running titles**: Raylib Arctic Outpost Survival (3,840 `eglSwapBuffers` in 45 s), Raylib Battle Kart Arena (2,580) and Raylib Arcade Factory Defense (1,740), each with `undefined symbols: 0`, no panic and its own `ANativeWindow` — `native=ANativeWindow(1280x720)` — reaching `eglCreateWindowSurface`. All thirteen previously running titles were re-run the same way and none regressed (Alex vs Bus 66,060 in 40 s, Raylib Flying Blocks 13,320 in 40 s, Penguin Dash 8,100 in 120 s, down to Cedinia 960 in 20 s), and no final log contains `native=null`.
- `docs/ANDROID.md`'s corpus section is now generated from the campaign's saved logs: one row per title with the log's name, the frame count taken from its **last** `eglSwapBuffers` line, and the count of `eglCreateWindowSurface … native=ANativeWindow(…)` lines as the window column, plus the five bytecode titles with the refusal text they print. Two claims it used to make did not survive the check and are corrected: Glory of Rome is 1,440 frames in 30 s (not 1,560) and GameBase 1,140 in 40 s, and the manifest-string test it warned about would have misclassified **twelve** runnable titles, not four.

### Fixed

- Every NativeActivity title in the corpus now draws into a native window the runtime really handed it, instead of `eglCreateWindowSurface(display, config, NULL)`. The titles were never at fault: the lifecycle log shows `onNativeWindowCreated 1280x720` and the app's glue acquiring the handle (`ANativeWindow_acquire(0x…)`); the window was dropped one layer later, in `src/eglpresent.c`'s native backend, which passed `P.nativeWindowValue` — the fbdev `{uint16 width, height}` description — to EGL, and that pointer is NULL exactly when there is no framebuffer to describe. With no description to give, the title's own `ANativeWindow` is what goes to EGL now (and the log says so), a real driver's `EGL_BAD_NATIVE_WINDOW` is no longer provoked, and the null GLES asks the platform API for the window's size instead of reading its bytes: `eglCreateWindowSurface config=3 native=ANativeWindow(1280x720) (0x116d350)`. A title that really passes `EGL_NO_NATIVE_WINDOW` still reads `native=null (nil)`, which is now distinguishable from the runtime having none. `tests/smoke/fake_game.c` registers `onNativeWindowCreated` and asserts the handle, its size through `ANativeWindow_getWidth/Height`, and that `activity->window` agrees.
- Four more native titles joined the corpus and each reaches a nonzero swap count with the window above: Raylib Bowling Alley (2,760 frames/45 s), Raylib Breakout Lab (2,520), Raylib Bomberman 1983 Lite (1,260) and Raylib Asteroid Salvage (1,260), all 0 unresolved and 0 panics — thirteen running titles in total, with the five bytecode titles still refusing by name in 0.41–0.98 s.

### Added

- The corpus grew from five APKs to fourteen, and nine titles now present frames: Alex vs Bus (**58,380 in 60 s**), Raylib Flying Blocks (20,700), Runner (3,420), OpenTrail (2,520), Raylib Battle City (1,740) joined Penguin Dash, GameBase, Glory of Rome and Cedinia, each with 0 unresolved imports and 0 panics; the other five (Shattered Pixel Dungeon, GLXY, Rocket Guardian, Tensy, Meritous) are bytecode apps that refuse by name with exit status 3 in 0.44–1.86 s. No runtime change was needed for the new titles, and that is the finding: four of them declare their *own* loader class (`…alexvsbus.NativeLoader`, `com.mahmoud.deno.NativeLoader`, `…raylibbattlecity.MainActivity`), so deciding from the manifest's activity string alone would have mislabelled runnable titles as unknown — the DEX-walk classifier shipped last round is what tells them apart, and `tests/smoke/launchkind_test.c` now carries that shape as a case. `docs/ANDROID.md` holds the full fourteen-row table with each title's frame count or its refusal and exit status.
- The whole APK corpus is now measured and accounted for, not just the titles that happened to work: Penguin Dash runs again (**9,300 presented frames in 120 s**, 0 unresolved imports, 0 panics), alongside GameBase (2,040/60 s), Glory of Rome (1,500/30 s) and Cedinia (1,080/20 s), and Shattered Pixel Dungeon refuses by name in 0.92 s with exit status 3. Two things were wrong that made Penguin look dead: its last two unresolved imports were `glVertexAttrib3f`/`glVertexAttrib4f` (constant vertex attributes, GL ES 2.0 §2.8 core, which no driver may be missing, so the null GLES now answers them), and a title whose glue runs its whole loop inside `onStart` used to leave the framework thread inside the app's own code forever — with no surface and no frame tick ever created. `activity.c` starts a helper thread before `onCreate`: if a lifecycle callback has not returned after 2 s, that thread creates and delivers the surface and takes over the ~60 Hz redraw tick and the Java callback pump; under 2 s it exits without touching anything, so titles that behave see the ordinary order. The cold-cache run of Penguin Dash spends ~30 s unpacking assets over the host's 9p share before its first frame, which is what the earlier "hang" actually was.
- The Java-only refusal is now covered by a test instead of a hand-run APK. The rule moved into `src/launchkind.c` (walk the activity's superclass chain through the APK's own DEX: `GameActivity` → drive, `NativeActivity` → drive, a framework `Activity` with nothing native in between → refuse), and `tests/smoke/launchkind_test.c` feeds it a synthetic class table shaped like the DEX index's answers — the libGDX launcher, a NativeActivity subclass from a real APK, a GameActivity subclass, a chain longer than the walk's bound, and an unreadable chain that must not be mistaken for bytecode. `docs/ANDROID.md` carries the corpus table with each title's measured frame count or its refusal line and exit status.
- The startup lock now covers the paths that were left. The Live Builder refuses every request while it is up (the CORS preflight still answers, so the builder can read the refusal), a plugin's `onStartup` action waits for the unlock instead of running behind the lock (and still runs when the unlock comes before the plugin scan), and a game a sleep stopped stays stopped until the code is entered — including on the wake path, where the lock screen comes with the next frame and the sleep's release runs first, so the release parks on the armed "after sleep" setting, not on a lock that is not up yet. The unlock then resumes it, and a frame drain gives a game back when a wake lock was armed but never came up. Reset settings, a restore from Backup & restore and a config-history rollback carry the lock's keys from the running session instead of taking the file's, so no settings file can turn the lock off (or on) without the code. A PC mouse clicks the lock's power choices like the pad does. A new hash is calibrated to the device: PBKDF2 stays at 120,000 iterations unless a one-time measurement on the hashing goroutine says this CPU would need longer than 0.7 s, and then only new hashes use fewer (never below 20,000); stored hashes keep the count they were written with. Tests cover the carry in both directions, the sleep's park before and after the lock is up, the frame drain that gives a parked game back, the power-row hit test, the calibration floor and ceiling, and that a calibrated hash still verifies.

- The interface catalogue is checked in CI, and a CLDR cardinal-rule table covers every language it ships. `tools/i18n-gaps` now checks as well as reports: it reads the catalogue parts too (`<code>.tour.json`, which the player merges, with the main file read first and its exact keys winning), fails on a duplicate key, an empty value, a `language` that disagrees with the file name, or a translation whose placeholders do not match its key's, and prints per language how many strings are translated, missing and left in English (a product name or acronym unchanged is not a gap). `make i18n-check` runs it, and the CI quick job does too. `pluralForm` follows the CLDR cardinal rules for every language in `uiLanguages`: French and Portuguese count zero as "one", Spanish, Italian, French and Portuguese have a "many" for exact millions, Japanese, Korean and Chinese have a single form, and the Slavic rules keep their four.
- A catalogue string with exactly one `%d` can now carry CLDR plural forms as an object (`one`, `few`, `many`, `other`) instead of a single wording; the count the existing pattern captured picks the form, so a formatted label needs no call-site change. The AutoEq panel's search match count (often 1–5) and headphone count are the first shipped strings to use it: Ukrainian and Russian carry one/few/many, French, Spanish, Italian and Brazilian Portuguese one/many/other, and German one/other for the match count; both lines are drawn through `renderText`, the translated path, and the row now measures its subtitle with `measureText` so a plural form is right-aligned at its own width. A missing category falls back to `other`, then to any form the catalogue has; a form whose placeholders differ from the key is dropped like a plain value's, and a count grouped by `formatNumber` (`12 345`, `12.345`, `12,345`) still picks a form while a decimal does not. `tools/i18n-gaps` shares the player's key and placeholder parser (`internal/uikey`), validates the shape, counts the key once and names an unknown category, an empty form, a pattern key's value or a plural form whose placeholders differ, a key the player's matcher rejects, or an object on a key with no single count; an exact key's value that names a placeholder is left out of the translated count and reported as ignored, as the player never draws it. The AutoEq panel with 1, 2 and 5 matches/headphones was not seen on a device.

- AndroidRT runs a fifth real title, GameBase, and what got it there was the GL surface's capability answers. GameBase is Bevy 0.15 → wgpu 23 → GLES on one 94 MB Rust library with no DEX. It stopped at `wgpu error: Validation Error … label = 'skybox_bind_group_layout': Too many bindings of type DynamicUniformBuffers in Whole pipeline, limit is 0, count was 2` — not because the title asks for something unusual, but because the null GLES behind this GPU-less host answered 0 for the GL ES uniform-block limits, and wgpu derives `max_dynamic_uniform_buffers_per_pipeline_layout` from them. Every number added is the floor the specification guarantees, quoted in the code: GL ES 3.0.6 §6.2 state tables for 12 vertex / 12 fragment uniform blocks, 16384-byte blocks and 1024/896 uniform components; GL ES 3.2 for 60 combined blocks, 72 uniform-buffer bindings, 8 draw buffers and 8 colour attachments; GL ES 3.1 for 16 vertex-attribute bindings and a 2048-byte attribute stride. None is tuned to an app, and 0 is a value no ES 3.x driver may report. The version string moved to ES 3.2 / GLSL ES 3.20 for the same reason in reverse: it is what those numbers answer to, and naga refuses GameBase's cube-array textures under a 3.00 profile. Two host-fidelity gaps the title then found are things a device has and the mock did not: a window surface's framebuffer is sRGB on Android (`EGL_KHR_gl_colorspace`, which wgpu turns into `supports_srgb()`), and without it Bevy is handed linear formats only, asks for an sRGB *view* of the surface instead, and wgpu refuses because the GLES/WebGL backend does not support `SURFACE_VIEW_FORMATS`; and ES 3.2 makes float colour buffers core (`EXT_color_buffer_float`), without which Bevy's tonemapping pass — an `Rgba16Float` target — is not renderable and the pipeline is rejected (`Color state [0] is invalid`). With those answered GameBase runs: Activity created and resumed, its window created at 1280×720, Bevy's own `Creating new window "Game Base"`, `eglSwapBuffers` #1 … **#1020 in 60 s**, zero undefined ELF imports, zero panics. Startup under qemu is slow (~30 s before the first frame), so a 30-second run shows the window and no frames yet; the 60-second run is the one that counts. Cedinia and Glory of Rome still run at their frame counts (900 swaps in 20 s; 1,200–1,560 in 30 s).
- A sixth title is refused by name instead of idling. Shattered Pixel Dungeon (`com.shatteredpixel.shatteredpixeldungeon`) loads 3240 classes, binds its `libgdx.so` with zero unresolved imports, and then had nothing to start: its activity is `AndroidLauncher`, Java bytecode extending `p` extending `android.app.Activity`, whose `onCreate` is what calls `initialize(new GDXGame(), …)`. The runner used to notice that the library exports GameActivity's glue, take the GameActivity path, and wait for a native main that only the app's Java would ever have started — a silent idle, which is worse than a refusal. It now classifies the manifest's activity by walking its superclass chain through the APK's own DEX: GameActivity → drive it, NativeActivity → drive it, a framework Activity with no native class in between → refuse with the reason and exit status 3. The refusal names the package and the activity class and says plainly that this runtime executes no bytecode and the title is out of Tier 1 scope. Regression: `tests/smoke/mockgl_test.c` now asserts every cap the GameBase work added (each ES 3.2 floor by name, the extension list, the version and GLSL strings), so deleting one fails the smoke suite instead of surfacing as an `undefined symbol` in a title's run.
- Auto-download is more careful and more persistent: desktop-only consoles are skipped before any lookup, and a failed automatic install is retried once after ten minutes instead of being abandoned for the whole run (or retried on every start). Tests pin the cooldown and the two-attempt cap.

- Auto-download now completes the job: when a compatible core finishes installing, the game that asked for it is started again automatically, with a resume marker so neither the gate nor Game Ready holds the retry. It also covers games with no launcher yet, choosing the first compatible published core from the same ranked table the Emulators page uses. Compatibility is tighter: refused builds and the glibc/architecture survey are checked before a download starts. Tests cover the system-wide choice and the new refusals.

- Automatic emulator download on launch: when a game's launch script names a core that is not installed, JukaHub now downloads a compatible build before the launch and asks the player to start the game again. A pure planner checks the game's system, device support, published index and GPU/refusal rules before anything is fetched, and the ordinary CRC/loader-checked installer does the download. One attempt per game per run avoids a retry loop, and Settings → Games & emulators has a **Download emulators for games** switch (on by default; off keeps the old manual flow). Tests cover the compatibility decisions and the setting.

- PS2 performance: the Smart Pro S has a new **PS2 uses all cores** switch, on by default, so ARMSX2 is no longer pinned to the A523's four fast cores by the heavy-game boost; turning it off restores the old pin. Parked cores are still brought online for the launch. On 1 GB handhelds the swap file is now 512 MB whenever the card has the 1 GB reserve (it was 256 MB except on 20 GB cards), giving long PS2 sessions more memory. Pure tests cover the pin decision, the switch and swap sizing.

- More Smart Pro S fixes: Automatic CPU speed now drives whichever A523 cluster is writable instead of refusing both when one policy is locked, and it finds `policy0`/`policy4` even when every core of a cluster is parked. The living water background keeps Low Power's 24 fps cadence on TG5050 rather than forcing 30 fps past the cap, cutting continuous Mali work while idle. Renderer creation asks for texture-target support explicitly so glass/effects do not silently vanish on Mali, with the granted capability logged at startup. Tests cover parked-cluster discovery, partial writability and the water cadence.

- Smart Pro S performance: **Faster menus** now keeps the 60 fps burst for the real boost window (4 s after returning to a screen, 6 s at startup) instead of dropping to 24 fps after 1.5 s while the CPU is still boosted. The A523's eight cores no longer write the same shared governor file eight times at launch and restore — one write per cluster — and the boot log now records whether the renderer can draw to textures, so a silent software/target fallback on Mali is visible. The Fan → Quiet note now states the actual 82 °C high and 85 °C emergency steps. Tests pin the boost deadline, frame profiles and per-policy dedup.

- Storage can be cleaned up. The Storage screen gains a **By kind** view (Y) that counts the card's space in eight kinds — games, media, downloads, saves & states, caches, backups, old versions and trash — from the app's own folders, bounded per kind and computed on a goroutine; A on a kind the app owns (caches, old versions, trash) empties it in one press behind a name-based safety check that refuses anything else, keeps the newest kept JukaHub version, and reports the bytes freed. The header warns at 90 % full, and at boot the card's FAT dirty flag is read from FAT[1] on the mounted device and reported once; a device the app may not open answers unknown rather than a false alarm. Counting and ordering, the per-kind bound, the clean-up's refusals and byte count, the keep-one version rule, the 90 % threshold, the FAT status bits and the longest-mount lookup are tested (`storage_kinds_test.go`); no card or handheld was here, so the view and the dirty read were not seen.

- AndroidRT runs a fourth real title, Glory of Rome, and the run found a wrong public constant. Glory of Rome (`com.danheskett.gloryofrome`, a raylib game in one 24 MB `libgloryofrome.so` plus a two-class DEX) starts as a NativeActivity title: 295 ELF imports bound, every one resolved, the APK's own `GloryOfRomeActivity` answered as the APK's Java code with defaults. It then did what a game does — loaded its resources, opened its window, baked its font, and presented **1,560 frames in 30 s** (≈52 fps) with no panic — after the runtime's GLES stand-in was completed for it. That stand-in is the repo's null GLES (`tests/smoke/mock_gles.c`), which was grown from a handful of functions into a GL ES 2.0/3.0 surface: the blend, depth and matrix state raylib reads (`glBlendFuncSeparate`, `glBlendEquationSeparate`, `glDepthFunc`, `glClearDepthf`, `glDetachShader`, `glVertexAttrib1fv`, and `glGetFloatv`, which answers the identity for a matrix rather than zeros — a matrix of zeros draws nothing), and the object generators wgpu (GameBase's Bevy renderer) needs, where a zero handle is a panic in glow: vertex arrays, samplers, queries, transform feedbacks, program pipelines, instanced draws, texture storage. Without the first seven, Glory of Rome bound 289 of its 295 imports and three GL calls trapped to zero; with them the run reports `undefined symbols: 0 — every import resolved`.
`- The second thing the same session measured was an actual mistake in the runtime: `src/aaudiosim.c` spelled AAudio's error codes one off the platform's (`AAUDIO_ERROR_ILLEGAL_ARGUMENT = -901` where Android's is −898, `INVALID_HANDLE = -904` where it is −892, and so on). An app does not compare those codes by name — oboe's C++ converts an AAudio result into its own `Result`, and oboe's Rust side looks that number up in a generated table with `unwrap()`, so a code one off is a None unwrap inside the app audio callback. With the platform's own values (−880…−899, gaps and all), GameBase's Bevy/cpal/oboe audio callback runs and the title moves on to its next step. `tests/smoke/aaudio_test.c` now checks the codes by platform literal through `AAudio_convertResultToText`, so the numbering cannot drift back silently, and the new `tests/smoke/mockgl_test.c` names the whole GL surface a real title draws against — remove one and the smoke suite fails at the link, not in a title's run as `undefined symbol`.
- AndroidRT runs a third real title, Cedinia, and the run found the two things that were missing. Cedinia (Czkawka's Android app, `io.github.qarmin.cedinia`) is a NativeActivity title whose APK carries no DEX at all: its Java lives *inside* `lib/arm64-v8a/libcedinia.so` as two DEX blobs — its own `CediniaActivity`/`CediniaFilePicker`/`CediniaPickerFragment` and Slint's `SlintAndroidJavaHelper`/`SlintInputView` — and Slint hands the second one to `dalvik.system.InMemoryDexClassLoader` while its window is being built. The runtime had neither that class nor its `DexClassLoader` fallback, so `FindClass` answered `null` and the app panicked at `androidwindowadapter.rs:177` with `NullPtr("FindClass result")` before any window existed. Both loaders are real classes now (`dalvik/system/BaseDexClassLoader` as their common parent, the constructors the bindings use), and the classes they resolve are phantoms with a name and a superclass whose members answer defaults — the same model the runtime already used for a learned APK's own DEX — because there is still no bytecode interpreter. `Class.forName(name, false, loader)` now consults the app's loader instead of answering `ClassNotFoundException`, a default-package name spelled `.Name` is the same class as `Name`, and the three queries the caller *dereferences* (`get_safe_area` and `get_view_rect`, both `Rect`, and `get_clipboard`, a `String`) answer real objects — no insets, the panel the runtime presents, an empty clipboard — instead of `null`, which is what had been aborting the app. `Throwable.addSuppressed`/`getSuppressed` and `Thread.setContextClassLoader` came next in the app's own order, and are answered too. The second gap was the frame itself: the runner had `onNativeWindowRedrawNeeded` in its callbacks table but never delivered it, so a NativeActivity app that draws on that callback (Slint's window adapter does) created its window and then sat in its event loop forever. The runner now asks for a frame at the display rate while the window is up and focused, which is what the framework's VSYNC does on a device. Proved by running the real ARM64 binary: AndroidRT was cross-built for aarch64 with zig, an Ubuntu 22.04 arm64 rootfs was put under `qemu-aarch64`, and Cedinia's own 20 MB APK was staged — the transcript shows `lifecycle: onCreate` → `cedinia: android_main: started` → `Slint backend initialised` → `launching app UI` → `onResume` → `onNativeWindowCreated 1280x720` → `onNativeWindowRedrawNeeded`, then `eglSwapBuffers` #1… #1020 in a 20-second run (≈51 fps) with **zero** undefined ELF imports and no panic, where the same binary used to abort at the class loader. Frames were counted against the runtime's own mock EGL/GLES (`tests/smoke/mock_gpu.c`, `tests/smoke/mock_gles.c`, cross-built for aarch64), because this machine has no GPU: the mock's EGL was grown to the full surface a real renderer resolves (platform displays, pbuffer and platform window surfaces, sync objects, image extensions, `eglGetProcAddress` answering its own exports and the GLES beside it) and its GLES from one function to a null GLES 3 with object numbering, caps and framebuffer answers — without which Skia's Ganesh context refused every render target (`Failed to allocate internal backend rendering target`) and never reached a swap. A new host test, `tests/smoke/jnidexloader_test.c`, drives the whole path through the `JNIEnv` tables (both loaders, `Class.forName` with the leading-dot name, `loadClass`, the helper's `Rect`/`String` answers, the `Throwable` and `Thread` members) and `run-smoke.sh` counts it; the suite is 52 passed, 0 failed on this host. What is *not* proved: the presenting itself on hardware — a real GPU, the firmware's own `libEGL`/`libGLESv2` and a panel were not involved, and the redraw rate was measured under qemu, not on the Smart Pro.

- RetroAchievements lists a game's achievements on its page. The page's More sheet gains an **Achievements** row whose second line says how many of the game's achievements are earned, and it opens a card naming every achievement with its points, description, display order and whether it is earned (and in hardcore) with the date. The list comes from `API_GetGameInfoAndUserProgress.php`, read in either shape the API has used (the documented id-keyed object and the array RAWeb issue 484 reports), validated entry by entry (id, title, duplicate, point clamp, display order, a 500-entry bound), and cached beside the completion cache in `retroachievements-games.json` — at most 40 games, 24 hours before a refresh — so the card opens offline and a failed refresh keeps the last list with one warning. The Web API key needed for the call was already kept in the device-bound secret store (`ENC:device-`, `TestRetroAchievementsKeyIsSealedAtRest`); nothing new touches it. Parsing, both answer shapes, cache round trip and bound, and a hand-edited cache's validation are tested (`raach_game_test.go`); the live list and the card's drawing need a signed-in device, so they are recorded in the hardware log.

- AndroidRT answers AAudio, the library modern titles look for first. SDL2 from 2.0.22, oboe, cpal and miniaudio all probe `libaaudio.so` before OpenSL ES, and a title that links it did not load at all while the runtime had no such library; `player/androidrt/src/aaudiosim.c` is it now — builder and output stream, a data callback for every burst or the app's own `AAudioStream_write`, the state machine an app waits on, and a stream clock (`getFramesWritten`/`getFramesRead`/`getTimestamp`) that reports what the sink actually took. Its PCM goes into the mixer feed the OpenSL ES player already uses, so S16 and float32 streams from either API are one 48 kHz stereo mix rather than a second device; rates this board cannot play answer `AAUDIO_ERROR_INVALID_RATE` (so an app lands on a rate it can hear), capture answers `AAUDIO_ERROR_UNIMPLEMENTED`, and closing from inside the data callback is safe. The bionic loader maps `libaaudio.so` to the runner, so both `DT_NEEDED` and `dlopen` find it. Proved on the host: `tests/smoke/aaudio_test.c` drives an oboe-shaped stream, the write() path, every refusal and a self-closing stream through the real ABI, with `WAVMIX_NO_THREAD=1` making the level check a number. The aarch64 cross-build and sound on the speaker remain unverified here.

- The YouTube client table updates without a release. The identities the native player call sends (client name, version, X-YouTube-Client-Name, user agent, Android SDK and OS version, in the order they are tried) now also come from `youtube-clients.json` in a release: the app checks the newest release at most once a day, in the background, takes the file's sha256 from the signed `release.json` the updater already verifies, downloads it only when that manifest lists it, checks the hash, validates every field, caches the verified bytes in `jukahub.cache` and uses them ahead of the built-in table for the player call, the stream check and the caption fetch. The file's array order is the try order. A table that is missing, unsigned, unlisted, oversized, dated in the future or malformed is one `logDebug` line and the built-in table keeps answering; a stale daily stamp never costs a play. Reading, ordering, field validation, hash refusal and the installed table winning over the built-in one are tested (`youtubeclients_test.go`); no release publishes the asset yet, so adoption on a device was not seen.

- AndroidRT plays GameBase's own audio. The second real title in the corpus is a Bevy (Rust) game — `bevy_audio` → `cpal 0.15` → `oboe` — and on a firmware without `libaaudio.so` oboe streams through OpenSL ES, so its sound arrives as float32 through an Android simple buffer queue. The first wall was the player the shim refused: oboe creates `SL_DATALOCATOR_ANDROIDSIMPLEBUFFERQUEUE` with `SL_ANDROID_DATAFORMAT_PCM_EX` (float32, representation 3), while `CreateAudioPlayer` accepted only the plain Khronos buffer queue and 16-bit `SL_DATAFORMAT_PCM`, so no stream was ever created and the title was silent. Both shapes are real now: the Android locator is accepted, PCM_EX's signed-int and float representations are read, `SL_IID_ANDROIDCONFIGURATION` exists (Set/GetConfiguration stored, the Java-proxy pair answering `FEATURE_UNSUPPORTED`), and float buffers are converted once on the way in. The player's PCM no longer opens a second ALSA stream either: `src/wavmix.c` gained a pushed-PCM feed — a 64 ms ring the app writes into at its own rate and channel count, resampled into the mixer's 48 kHz stereo and mixed in the same pass as every decoded voice, with write back-pressure that keeps the player's callback and position clock in step with playback, and `GetPosition`/`GetPlayState`/buffer callbacks answering from what was consumed. `AudioTrack.getMinBufferSize` now refuses rates this board cannot play (96 and 192 kHz answer `ERROR_BAD_VALUE`, as a device does), which is what makes cpal settle on 48 kHz stereo float32 — the mixer's own rate — instead of probing upward. Proved on the title's real asset, not a fixture: `tests/smoke/gbaudio_test.c` reads `assets/bounce.wav` (22050 Hz mono, 3969 frames, 180 ms) out of `gamebase.apk`, decodes it through `apak_wavmixLoadMemory` with the decoded length checked against the RIFF header and audible RMS required, then creates an oboe-shaped player, pushes the same samples as float32, and requires them to reach the mixer audibly with every enqueued buffer's callback fired and `GetPosition` reaching the file's own 180 ms; `MediaPlayer` on the same asset answers `getDuration`/`isPlaying`/`getCurrentPosition` from the decoded track. MP3/AAC still have no decoder. `run-smoke.sh` is green on this host; the aarch64 cross-build and the speaker itself remain unverified here.

- Quick Settings lists the pads: a **Controllers** row names each connected pad with the player number Local play gave it and its battery — the kernel's BlueZ reading where it names the pad, so a handheld shows the real percentage and a pad on a cable reads *wired*, and SDL's own power level everywhere else, Windows included — and opens the Bluetooth page for the details. Every seated pad gets its player's colour on its light where it has one, and the numbering is Local play's own. The list, the battery precedence and the line are tested; a real pad's light and battery were not seen (recorded in the hardware log).

- The web builder can import a theme JSON made by `--theme-from-image`: a toolbar button reads the file, validates all 18 colour roles, applies the three typed colours and background to the design and keeps the full palette in Custom for export. jsdom tests cover the patch, rejection of bad colours and the file-input path.

- A game page that leads with what it is for: **Play**, **Resume** (the newest save state) and **Options** are the first three actions, ahead of More, Favorite, Tags, Rate, Description, Notes and History; Resume falls back to Play when the game has no states, so it is never a dead button. The page also draws the last two weeks as a small playtime graph, summed per day from the game's own session log by console and title, beside the existing hero art, description, achievements, last played and save-state screenshots. The graph's aggregation is tested; the drawing was not viewed on a device (recorded in the hardware log).

- Windows toast payloads: `--toast <title> <message> [tag]` builds a bounded, XML-escaped ToastGeneric notification and shows it on Windows when `windowsToasts` and `toastAUMID` are set in `jukauser.json`. The XML is passed to PowerShell as base64 so user text cannot break the script; the payload, tag rules and opt-in switch are tested.

- Two quiet switches. Settings → General → **Trophies** turns JukaHub's own trophy system off: nothing new is awarded, reported or counted, no celebration card is queued and the top bar's cup hangs no count, while what was earned stays in the trophy room and the Confetti style and the cup's place in the bar keep their own settings. Settings → Power & battery → **Music on the idle screen** stops the clock dock's **A** from starting the music folder or internet radio; it only pauses and resumes what is already loaded, and the dock fetches no station list. Both are custom keys (`trophiesEnabled`, `idleMusic`), default on, and off needs no restart. Backend: the cached switch and the event gates in `trophy_events.go`, the award gate in `playtime.go` (`trophyUnlockPass`, bound through `playtimeInit`), the card gate in `trophy_celebrate.go`, the badge gate in `header_trophy.go`, the dock's switch in `ambient.go` (`ambientTogglePlayback`, `ambientEnter`) and the two rows in `setmodel.go`; `off_switches_test.go` checks events, unlocks, cards, the cup's count, turning the switch back on, and the dock's key in its string and JSON forms. Not checked: the two rows drawn on a handheld, and a dock left idle with the switch off on a real card.

- AndroidRT plays a shipped title's music. Ogg Vorbis decodes now: `src/oggvorbis.c` drives the vendored public-domain `stb_vorbis` and converts any stream (44.1 kHz, 48 kHz, mono or stereo) into the mixer's one PCM format, so an `.ogg` goes through the same `apak_wavmixLoadMemory` → 48 kHz stereo sample → ALSA path a WAV effect already took, with no parallel decoder path. `android.media.MediaPlayer` became real with it: `setDataSource(String)` takes the path the app passes — including the absolute `<dataDir>/assets/…` form an engine builds, now resolved into the APK's own entry — `prepare()` decodes the track, `start()` plays it as a looping voice into the same sink the effects use, and `getDuration()`, `getCurrentPosition()`, `seekTo()`, `pause()` and `release()` answer from the decoded track instead of a stub. That is the path SFML's `sf::Music` takes on Android, so Penguin Dash's ten music tracks now sound instead of being skipped; MP3 is still not decoded and says so once. Proved on the host with the real files, not fixtures: `tests/smoke/oggmusic_test.c` reads two of Penguin's own tracks out of its APK (one 44.1 kHz, one 48 kHz), checks the decoded length against the Ogg granule position the file itself records, mixes eight seconds of each and requires audible RMS, then drives `MediaPlayer`'s `setDataSource`/`prepare`/`start`/`getDuration`/`getCurrentPosition`/`seekTo`/`setVolume`/`pause`/`release` through the `JNIEnv` tables and mixes the player's own audio. `jniapp_test.c` now asserts the opposite of what it used to — the Penguin track it names `isPlaying` true at the decoded length — because the music really plays. `run-smoke.sh` is green on this host; the aarch64 cross-build and the speaker itself remain unverified here.

- AndroidRT answers the second real title measured against it. GameBase ships no DEX — a manifest, assets and one 94 MB `lib/arm64-v8a/libgame_base.so`, a Rust game on the `jni` crate — so its whole surface is readable from that binary: 213 ELF imports (all answered by the runtime or the libc it binds to) and thirteen Java class names, twelve of which already worked. The missing one was `android.media.AudioDeviceInfo`: `AudioManager.getDevices` now lists the handheld's speaker and its microphone as real objects with their type, sample rates, channel counts and encoding, which is what an audio backend enumerates before it opens a stream, and the class's `TYPE_*` constants carry those same numbers. The measurement also found `InputDevice.getDevice` answering a device for any id at all — it returns `null` for an id the handheld does not have now, as Android does. `tests/smoke/jnigame_test.c` reads that library out of its 21 MB APK (a 94 MB deflated entry, decoded by the runtime's own inflater), checks every class name the library carries, and drives the calls its bootstrap makes — Activity's window, decor view, assets and Application, KeyCharacterMap, InputDevice, `Build$VERSION.SDK_INT` through GetStaticFieldID, and the audio device list — through the `JNIEnv` tables, requiring a report of zero unknown classes and zero unimplemented members. `run-smoke.sh` is green on this host; whether the game itself starts on the Smart Pro is still unproven.

- AndroidRT opens any file inside an app's APK, compressed or not. An APK is a zip and a packer DEFLATEs nearly all of it, so the runtime now carries its own RFC 1951 decoder (`player/androidrt/src/inflate.c`: stored, fixed-Huffman and dynamic-Huffman blocks, every length/distance code, a 32 KiB window so a large entry is decoded in pieces) instead of loading the firmware's zlib. `AAssetManager_open`/`AAsset_read` — what an app's native code binds to — serve `assets/` and `res/` entries straight out of the archive on the card: stored data is read in place, deflated data is decoded as it is read, nothing is extracted to disk first, and there is no host-only shortcut. The zip reader itself (same file set, `apkzip.c`) is no longer POSIX-only: Windows seeks a `FILE` under a mutex where it has no `pread`, so the host tests read the very archive the device would. A corrupt, truncated or unsupported entry is a clean error with a reason rather than a short buffer handed to the app as data. Proven on the host: a new `player/androidrt/tests/smoke/apkzip_test.c` writes a real zip whose entries are stored, a fixed-Huffman block, a dynamic-Huffman block, several blocks in one stream and an entry far from the start of the file, and requires the exact bytes back (it carries a small deflate encoder, so no compressor binary or network is involved); truncated, corrupt, unknown-method, missing-entry and truncated-archive inputs are all asserted to fail cleanly; pointed at Penguin Dash's 43 MB APK it decodes every one of the 697 entries to its declared size. `jniapp_test.c` no longer uses an extracted copy of anything: it reads the game's library out of the APK, opens `assets/sounds/pickup1.wav` through `AAssetManager`, and has `SoundPool` decode and play that same entry, checking the decoded length against the WAV header. `run-smoke.sh` is green on this host; the aarch64 cross-build and a device launch remain unverified here.

- AndroidRT plays a title's own sound effects. `android.media.SoundPool` no longer answers "not loaded": `src/wavmix.c` decodes the WAV effects NDK games ship (8- or 16-bit PCM, mono or stereo, any rate, resampled to 48 kHz stereo), finds them at the path the app names, in the game's data folder or inside the APK's `assets/`, and mixes every playing voice — per-channel volume, `getRate`, `setLoop`, `stop`/`pause`/`resume`, `unload`, and a `release` that frees only what its own pool loaded — into the same ALSA device the OpenSL ES shim writes to, pacing silently when the firmware has no sound device. A compressed effect (OGG/MP3) still answers `0` with the reason, and `MediaPlayer` still has no music decoder. Proved on the host: the new `player/androidrt/tests/smoke/wavmix_test.c` builds the WAV variants a title ships, decodes them and checks the mix frame by frame (level, centring, per-channel volume, rate, looping, `unload`, refusal of 24-bit and non-WAV files), and `jniapp_test.c` now loads one of Penguin Dash's own `assets/sounds/*.wav` effects out of its APK and plays it through `SoundPool`'s methods. `run-smoke.sh` is green on this host (14/14); the aarch64 cross-build and sound on the device remain unverified here.

- AndroidRT answers the two classes Penguin Dash's native library actually asks Java for. Measured from the APK itself rather than the docs: its `classes.dex` holds only `BuildConfig`/`R`, so it starts in native code, and `lib/arm64-v8a/libpenguindash.so` names exactly `android/media/SoundPool` and `android/media/MediaPlayer` — neither of which the runtime had, so its whole audio path dead-ended on a `null` class. Both now answer Android's own contract (`SoundPool(int,int,int)`, `load(String,int)`, `play(int,float,float,int,int,float)`, `stop`, `setVolume`, `release`; `MediaPlayer()`, `setDataSource`, `prepare`, `start`, `isPlaying`, `setVolume`, `setLooping`, `reset`, `release`): at the time neither had a decoder, so `load` answered `0` — Android's "not loaded" — `play` answered `0`, playback was off, and each said why once in the log (the WAV decoder above makes `load` play those effects now). A new host test (`player/androidrt/tests/smoke/jniapp_test.c`, part of `run-smoke.sh` on both hosts) scans that APK's arm64 library for the framework names it asks for, drives those exact calls through the `JNIEnv` tables with `GetMethodID` (instance lookups, so a static/instance mistake cannot hide) and requires the compatibility report to read zero unknown classes and zero unimplemented members. Sound itself still needs a decoder — a device item.

- AndroidRT answers the Android services a native app asks for before its first frame: `getSystemService` now returns a `ConnectivityManager` (its `NetworkInfo` reports the interface JukaHub runs on), a `PowerManager` whose wake lock acquires and releases, a `Vibrator` that truthfully has no motor, a `BatteryManager` reading the firmware's `/sys/class/power_supply` files (`Integer.MIN_VALUE` for a property it lacks, as Android answers) and a `DisplayManager` for the one panel; `Context`'s `*_SERVICE` constants hold the names it answers, and `android.os.Environment` gives the folders an app saves into. A service the device really has not stays `null` and says so once in the log. Host-tested through the JNI function tables (`player/androidrt/tests/smoke/jniservices_test.c`, part of `run-smoke.sh` on both hosts).

- TV guide playlists: `--tvguide-url <playlist.m3u> [channel]` follows the `#EXTM3U` `url-tvg` attribute, fetches the XMLTV guide over http/https with a size cap and a 30-minute in-memory cache, and prints now/next. Settings bundle: `--bundle export|import <file.zip>` carries only an allowlist of settings and theme files, pins SHA-256 for every entry, refuses unsafe paths and verifies all bytes before writing any of them.

- Recent screens switcher: Ctrl+Tab (or Alt+Tab when the window manager delivers it) opens a sheet of the last five distinct screens, newest first; on a pad, holding Start and letting go opens it, and Start → Tools → Recent screens offers the same list. A Start tap still opens the Start menu on release, so a hold never flashes the menu first. The MRU lookup skips stale and current scenes, and choosing a card makes an ordinary scene change. A Steam Input pad-style option names Start/Select and the shoulders the way Steam Input prints them.

- Files that forgive: deleting an entry moves it into a per-volume `.trash` folder that is bounded by age (30 days) and size (1 GiB), with an "Empty trash" action in the Files sheet; typing filters the listing as you type (Backspace trims, Esc clears); Paste now runs off the main thread with a "Pasting…" progress toast and refreshes the list on completion. Zip/unzip support was already present.

- Build root: `build` and `check` now run as an unprivileged `jukabuild` user (via `chroot ... runuser`), owning only `DEPS_PREFIX`, `/tmp/jukahub-*` and `player/native/bin`; `create` and package installs stay root. Shell syntax checked.

- Keyboard profiles: `--key-profile list|save|name|file.json` validates key combos against a small action allowlist, rejects duplicate bindings and stores named profiles in `jukauser.json`; scene-specific bindings win over global ones. Community widgets: `--widget list|status|add|remove|grid` manages a six-widget catalogue, stores enabled ids and packs them into a bounded row-major grid. Both have pure, tested parsing and persistence.

- Surround layout maths: `JukaHub --surround <from> <to> [samples]` prints ITU channel positions and applies a tested downmix (5.1→stereo, 7.1→5.1). Layout-to-layout mapping stays the identity, upmixing is refused, and short frames count missing channels as silence.

- Two toys: `JukaHub --time-capsule seal|list|open <...>` seals a note until a future date and refuses to reveal the text early (a toy guard, not encryption), and `--secret-code up,right,down,left` matches bounded pad gestures and remembers unlocked ids in `jukauser.json`. Both have pure, tested matching and file round trips.

- Main gained two tiles: **Themes** opens the theme gallery and **From image** borrows the Files screen to make a palette from a picture, saves it as a normal theme and applies it immediately. The bottom row is now eight equal tiles in both shipped configs, with focus-graph edges and tests for the new cards. Theme ids are slugs plus a short path hash so two pictures with the same name stay separate.

- A speedrun stopwatch: `JukaHub --speedrun <game> <start|split|status|splits|finish|reset> [name]` records named splits and a saved personal best in `data/speedruns.json`. A split clock that moves backwards cannot make a split negative; formatting, split maths, best tracking and file round trip are tested. Auto-splitting is not included — it needs game memory reads.

- Kodi remote: `JukaHub --kodi <host[:port]> <ping|status|now|play|pause|stop|next|previous|volume|seek> [arg]` talks JSON-RPC to a box on the LAN. Credentials come from `KODI_USER`/`KODI_PASS` rather than the command line; requests, replies, Kodi errors and now-playing titles are tested against a local server.
- Theme from an image: `JukaHub --theme-from-image <image> <out.json> [name]` reduces a picture to sixteen median-cut colours and fills every role of a loadable theme file. Text and background are clamped to readable extremes for flat images; palette extraction, role mapping and the CLI are tested.

- A local arcade leaderboard: `JukaHub --arcade-score <game> <player> <score>` records a run and prints its rank, and `--arcade-top <game> [n]` prints the best scores. The table is bounded, deduplicates retries by id and breaks ties by timestamp then id; tests cover ranking, replacement and file round trip.

- PortMaster ports that start RetroArch: a port script starts the RetroArch its `control.txt` picks, and for a firmware it does not name that is `/usr/bin/retroarch`, where stock TrimUI keeps none — 2048 stopped at once with `/usr/bin/retroarch: No such file or directory` (JH-SGEFJ2), and the launch card had no cause to name. A port's launch now runs in the mount namespace it already gets for a real `/bin/bash`, whose `/usr/bin` holds the firmware's own entries plus `retroarch`, a wrapper that starts the card's RetroArch with `HOME` in its folder and the process named `retroarch` (the port's own folder stays the working directory); that name is the one a port hands its key mapper — `$GPTOKEYB "retroarch"` becomes `gptokeyb -sudokill retroarch` — which ends the program by it (`pidof`/`pgrep`/`killall retroarch`), as the port script's own cleanup does. The source is the port's `control.txt` (`GPTOKEYB="$ESUDO $controlfolder/gptokeyb $ESUDOKILL"`, `ESUDOKILL="-sudokill"`) and gptokeyb's `handleKillApplication`. The firmware is not changed, the cover ends with the launch, `portRetroArch: "off"` turns it off, and the launch card names a missing RetroArch instead of finding no cause.

- Sound packs as data: five built-in scores (chime, confirm, cancel, trophy, alarm) and quiet `-soft` variants render into 16-bit mono WAV with a short fade on every note, so no sample files are needed. `JukaHub --sound-pack list` shows the variants and `--sound-pack <name> <out.wav> [rate]` writes one; the synthesis and header are tested.

- Clock faces: `JukaHub --clock-face <analogue|digital|minimal> <out.svg> [HH:MM]` renders a face at any size with a deterministic, bounded pixel shift that changes each minute for OLED wear. Hand angles, tick placement, the shift and SVG validity are tested; wiring the faces into the screensaver and dock as a theme token remains.

- Per-game colour filters: six SVG-style presets (grayscale, sepia and the three colour-vision variants, plus vivid) and custom 20-term matrices. `JukaHub --game-filter <game> <filter|none>` stores or clears one per game in `jukauser.json`, and `--color-filter <filter> <in> <out>` applies it to an image file atomically; the matrix maths and config round trip are tested.

- PS Remote Play: **L1 + L2** is L3 and **R1 + R2** is R3 in a stream, so a handheld whose sticks do not press in (the original Smart Pro) has both stick clicks; the trigger has to be pulled past three quarters (a part throttle is still a trigger), both buttons stay off the console while the chord is held, and only the handheld's own pad does it, so a Bluetooth pad keeps its own clicks and its aim/fire. The volume keys are unchanged — they still move the level — and the stream now shows JukaHub's volume card (level and bar) when they are pressed: `chiaki-stream` reads the same input devices without grabbing them and takes the level from the firmware's `system.json` once keymon has written it. The record parser, the chord and the level parser are covered by host tests.

- Comic page indexing: `JukaHub --comic-pages <comic.cbz|folder>` lists a CBZ/ZIP archive or a folder of loose images in natural reading order (`page2` before `page10`), skipping metadata files. A pure helper also groups pages into left-to-right or right-to-left spreads with a standalone cover; tests cover ordering, spreads, archives and folders.

- Opt-in Discord Rich Presence over Discord's local IPC pipe: with `discordPresence: true` and your own Discord application id in `discordClientID` in `jukauser.json`, a game launch publishes the title and "Playing on JukaHub" through the named pipe (Windows) or Unix socket. No account token, HTTP call or background process is used; the handshake/activity/close framing is tested against a fake pipe, and a missing or unreachable Discord is silent.

- Secrets are now tied to the device instead of a key compiled into every
  build (SEC-8). Windows seals a random key with DPAPI in
  `%APPDATA%\JukaHub\secret.key`; Linux and the Smart Pro use a random `0600` file in the hidden
  `.userdata/jukahub` folder, mixed with `/etc/machine-id`, so copying the card
  does not copy a usable key. Existing ENC: values are opened once with the old
  built-in key and re-encrypted by the startup sweep across the config and the
  JSON stores. A config copied from another device is detected by its
  `device-…` key id: the unreadable setting is cleared and a toast asks for it
  again instead of showing an ENC: blob. RetroAchievements keys are sealed in
  `retroachievements.json` (plaintext files migrate on load), and Discord now
  accepts only bot or OAuth bearer tokens, never a user/self-bot token.
  Verification: Windows tests cover DPAPI creation, round trip and copied-key
  failure; Linux/WSL tests cover the `0600` key file, migration, RA sealing and
  the bearer/bot header choice. The real Windows binary's `-set-secret` /
  `-check-secrets` commands wrote a `device-…` value, checked it with its own
  key, and failed with exit 1 and an "encrypted on another device" message
  when given a second key file. Not checked: a real handheld or copying a card
  between two units, because this host has no device.

- `JukaHub --list-xbox360 <folder>` finds extensionless Xbox 360 STFS packages (`LIVE`, `PIRS`, `CON `) and titles them from the header's display-name field, with the title-name field as a fallback. The scan reads only each file's first 8 KiB and never changes a package.

- TV guide reader: `JukaHub --tvguide <guide.xml> [channel]` prints now/next from an XMLTV file, with correct XMLTV UTC offsets and a channel filter. The parser and time comparison are pure and tested; the player card still needs to show the result automatically.

- The JukaHub OS launcher now watches updates like `player/launch.sh`
  (REL-15): `player/cmd/jukaboot/launch_linux.go` exports
  `JUKAHUB_UPDATE_PROBATION=1` and `os/smartpro/launch.sh` supports the same
  `.update-probation` / `.start-check` protocol. A new build that does not
  report `ready` within 120 seconds (45 on a retry) gets SIGABRT, its saved
  files are restored once, and `.update-rescued` tells the restored build what
  happened; an interrupted restore is finished on the next start. Verification:
  the Linux jukaboot tests (parser, restore, counters, verdict, hang and ready
  watchdog) pass in WSL, a temporary integration test drove the real
  `runLauncher` loop with a hanging stub and got the old build back, and an
  end-to-end WSL run of `os/smartpro/launch.sh` restored the old build and
  wrote `.update-rescued`; the ready and interrupted-restore paths also
  passed. Not checked: a real handheld or the jukaboot-as-process-1 boot,
  because this host is x86_64 and has no device.

- Remote Play helper dependencies come only from checksum-pinned sources
  (TEST-17): miniupnpc is fetched from the `miniupnpc_2_2_8` GitHub archive
  with its SHA-256 checked instead of a mutable git checkout, and
  `BUILDINFO.txt` records that URL and digest. libevent's release digest was
  rechecked, and chiaki-ng's configure still runs with
  `-DFETCHCONTENT_FULLY_DISCONNECTED=ON`. Verification: extracted the pinned
  tarball and confirmed `miniupnpc/CMakeLists.txt`; built and installed
  `libminiupnpc.a` and `miniupnpc.pc` with the same static, no-shared CMake
  options in an Alpine WSL environment; `build-helpers.sh` and
  `build-root.sh` pass `bash -n`. Not checked: the full aarch64 helper build
  and NEEDED sweep on the release root, because this host is x86_64.

- The randomizer's IPS/BPS applier: `JukaHub --apply-patch <patch> <input> <output>` writes a patched copy atomically without touching the original. Truncated or oversized records are refused, and tests cover IPS writes/RLE, all four BPS commands and the file path.

- Save forensics: `JukaHub --diff-saves <older> <newer>` compares two Save Manager snapshot directories by manifest and prints added, removed and changed files (root slug kept, so two games' `save1.sav` do not collide). Restoring is never touched; the diff itself is pure and tested.

- The web builder's single `script.js` is split into ES modules by concern (WEB-1)
  under `web/builder/` (canvas, inspector, scenes, history, elements,
  export/import, validation, settings, widgets, AI, actions), with
  `web/builder/main.js` as the module graph and the existing gallery and live
  device files imported as modules too. `script.js` is now only the shared
  classic bootstrap (the service-worker registration), loaded once in both
  paths; `index.html` loads the same concern files as `nomodule` scripts so
  jsdom and older browsers keep the old execution order. Modern Chromium runs
  the shared bootstrap and the module graph, never the nomodule concerns. The
  concern files publish the original top-level functions and state through
  live `globalThis` properties, so existing callers and tests keep their public
  surface. The CSP is unchanged (`script-src 'self'`, no inline/eval).
  `tests/web/module-split.test.mjs` checks the module entry, the complete
  fallback order, the shared bootstrap (exactly one service-worker
  registration), the per-concern files, and the CSP; it fails against the old
  page (`index.html has no module entry`) and passes now. Verification: the
  full jsdom suite (187 tests) and the Playwright suite (17 tests, real
  Chromium under `_headers`) both pass. Offline verification found a separate
  release blocker in the other process's service worker: its v1 install cache
  still lists only the pre-split files, so a fresh install followed by an
  offline reload served the cached `index.html` but never initialized the
  builder (`buildEditorConfig` was absent). Required change in `sw.js`: add
  `./web/builder/main.js` and every `./web/builder/*.js` concern to `FILES`, and
  bump `CACHE` to a new version (for example `jukahub-builder-v2`) so existing
  clients do not keep the stale shell. The same probe also showed pre-existing
  uncached first-party requests for `normalize-loader.js`, the Inter font
  files and `favicon.svg`; they do not prevent the builder from initializing,
  but must be added too for a completely failure-free offline reload. `sw.js`
  was left untouched because it is in-flight PWA work from another process.

- Trophy unlocks and completed installs now post to the opt-in webhook as well as game launches, and the web builder is a PWA: a versioned service worker caches its own files for offline use and a toast offers a reload when a new version finishes installing.

- Text typed on the Phone Companion reaches a running Windows program through
  the JukaHub Mouse device (APP-22). While a Wine/Weston session owns the
  screen, `companionSink` sends text and named keys to the session's uinput
  keyboard instead of the parked main loop; the bridge types them on its own
  loop, so the mouse engine and the pad's mouse state are untouched. Text is
  converted to a US-layout key plan with Shift for uppercase and punctuation,
  and each key gets its own press/release frame. Backend:
  `vcursor_bridge_linux.go` (typing queue, `typePending`), `vcursor_evdev.go`
  (`mbridgeTextEvents`, `mbridgeNamedKeyEvents`), `companion.go`
  (`companionSink`); `vcursor_evdev_test.go` checks the exact `Hi!` event
  sequence, keyboard-row letters, Shift and named Enter, and that unsupported
  Unicode produces no events. The test fails against a no-op converter (no
  events) and passes with the real one. Limitation: only what a US layout can
  type is sent; accented and non-Latin characters are left out. Not checked:
  an actual uinput device with a Windows program on the handheld.

- ES module imports are live bindings (APP-10). The module transform no
  longer copies imported names with `const`; it exposes them through
  `__jh.scope`, a small object of per-name getters, and wraps the module body
  in a `with` around the strict async function. JavaScript's own lexical scope
  resolves a local declaration or a property name first, so the rewrite needs
  no spelling-based substitution, while every imported reference reads the
  exporting module's namespace at use time. An exported `let` changed after
  the importer ran is therefore seen, including across a cycle where the
  existing loader evaluates dependencies first and exposes not-yet-run
  namespaces through forwarding stubs. Backend: `webdom_module.go` (scope
  entries in place of import bindings), `webdom/85_scripts.js`
  (`modContext.scope`); `webdom_module_live_test.go` runs two transformed
  modules in goja in a cycle, reassigns an exported `let`, and checks a local
  variable and an object property with the imported spelling stay untouched.
  The test fails against the pre-change transform (`read after bump = 0`,
  imported binding was a copy) and passes against this one. Not checked: a
  real site in the browser UI, or a full page with the production script
  loader.

- Opt-in event webhooks: with `eventWebhooks: true` and an HTTPS `eventWebhookURL` in `jukauser.json`, a game launch POSTs a small JSON event (`event`, `name`, `at`) through a bounded queue that drops the oldest when the receiver is down. No config, keys or device identifiers are sent, and a slow or offline endpoint never holds up play.

- `JukaHub --add-steam-shortcut [account id]` adds JukaHub to the signed-in Steam library without opening a window (idea: Add JukaHub to Steam). The binary KeyValues file is appended to rather than rewritten, so existing shortcuts keep their exact bytes and value types; tests check the entry and the append.

- Podcasts now work offline (MED-8). In the Podcasts panel, **D** queues the
  selected episode through the existing Downloads queue (a direct enclosure
  URL goes to yt-dlp like any other audio link), and the player uses the
  completed row's file instead of the stream; **O** writes the subscriptions to
  `podcasts.opml` in the data folder and **I** imports one, accepting nested
  folders, collapsing duplicates and refusing non-HTTP feeds. Podcasting 2.0
  chapter sidecars are read from `<podcast:chapters>` and loaded lazily when an
  episode plays, into the same chapter cache the player's chapter rows read
  (including a podcast episode in a multi-episode queue); a played-to-the-end
  downloaded episode removes its file and finished Downloads row. Backend:
  `podcast_offline.go`, `podcastEpisode.ChaptersURL`/`podcastEpisodeTracks` in
  `podcasts.go`, the podcast fields, chapter-row condition and end hook in
  `musicplayer.go`, and the
  podcast case in `musicChapters`/`musicPlayChapter` in
  `audiobook_chapters.go`; `podcast_offline_test.go` uses synthetic OPML and
  chapter JSON, an in-memory download runner writing a temporary file, and the
  real end-of-playback hook. The tests were run red against a temporary no-op
  overlay (seven failures) and green against the implementation. Not checked: a
  real yt-dlp/network transfer, a live chapters HTTP fetch, or the panel keys
  and chapter rows on a running screen.

- Music can crossfade and normalise loudness (MED-7): **Crossfade** in Audio settings is off at 0 and overlaps 0–10 seconds of the current track's tail with the next one, using an equal-power S16LE mixer; the next track's head is pre-decoded so its decoder starts at the mixed offset instead of replaying it. **ReplayGain** reads ffprobe's track gain tags (album gain when a track has none), applies the linear gain to the normal PCM path and limits it at the tagged peak; missing tags leave the track unchanged. Both gates are explicitly off in bit-perfect mode. Backend: `musicmix.go`, the normal decode loop and next-track offset in `musicplayer.go`, and the two rows in `musicsettings.go`; `musicmix_test.go` uses synthetic stereo buffers to check the equal-power envelope, sample-accurate mix boundaries, smooth join, overlap length, clipping, tag parsing, album fallback, missing tags, peak limiting, sample application and the bit-perfect gate. The tests were run red against a temporary identity-gain/stub overlay and green against the implementation. Not checked: how a real crossfade sounds on a device, or two real tagged tracks through a DAC.

- A **Seasonal palette** option under Settings → Display & theme: with the time-of-day schedule on, an unchosen day theme follows the date (lavender in winter, sakura in spring, sand in summer, sunset in autumn). A day theme picked by hand still wins, and turning the option off restores the previous default.

- The Box64 source record is exact and checked (TEST-18): the comment above `BOX64_COMMIT` now names its full commit (`2f130fa…`) alongside the AUR `box64 0.4.4-1` PKGBUILD and SHA-256 it was verified against; `TestBox64SourceRecord` requires the tag to be `v<version>`, the commit to be full 40-hex, and the comment to carry that commit, the AUR package/version, the v0.4.4 tarball name and a 64-hex digest. Verified this pass: the AUR digest `99c6de4…` matches the downloaded v0.4.4 tarball, and its regular files match a checkout of the pinned commit (the Git symlinks under `x64lib/` are the only archive members the Windows extraction could not create). Not checked: a full helper build.

- Two ideas from the parking lot are now features: `JukaHub --scene <name> [file]` starts on a named scene and opens a passed file or URL once the UI is up (pure argument parsing and tests in `openwith_args.go`), and the playtime HTML export names a play style ("Night owl", "Explorer", "One-game completionist", "Marathon player", "All-rounder") with the numbers behind it, from the sessions already kept for Wrapped.

- The Windows release archive now carries the game-audio plugin (SND-11): the `build-and-publish-windows` job runs `player/spatialfx/stage-windows.sh`, which builds `jukahub-spatial.dll` with `TARGET=windows`, runs `build.sh`'s architecture, import and export checks, and puts it at `lib/jukahub-spatial.dll` beside `JukaHub.exe` before `JukaHub-Windows.zip` is made — the path `defaultSpatialPluginLocate` already looks in. Backend: the new staging script, one workflow step, and `TestWindowsReleaseStagesTheGameAudioPlugin`, which checks the workflow wiring and builds and stages a real DLL, asserting its PE header and both exported filter symbols. Not checked: a RetroArch game playing through the filter on Windows (no Windows RetroArch or game run).

- Every icon draws its outlines at one weight (UX-4): the three glyphs that still overrode the base stroke — `juka`, `emu-xbox` and `emu-pce` — now use it, and the Packages box lost its solid top face, so it is an outline like the other object glyphs. Dots and knockout gaps keep their deliberate widths. Backend: `icondefs.go`; `iconstroke_test.go` parses all 415 definitions and fails on any non-dot, non-knockout op whose width is not the base 1, and on a filled Packages op. The atlas is built from these definitions at runtime, so it re-bakes on the next run. Not checked: the glyphs' appearance at 32 px (the rule is structural; no screen was reviewed).

- Every scene can be dumped as stills (TEST-1): `JukaHub --scene-dump <dir>` starts one child per canvas size (1280×720 and 960×720), walks every configured scene — 106 pages in the shipped config, Browser included — writes `<dir>/<size>/<scene>.png`, and quits. The walk switches scenes instantly instead of fading, keeps dirty-frame presentation awake so it does not park at 1 Hz, and skips Exit because opening it quits. Screenshots now encode with `BestSpeed`; the default compression spent most of a second on each 1280×720 frame. Backend: `screenshotmode.go` (`--scene-dump`, `--canvas`, `shotDumpSteps`, `shotDumpEnter`), `main.go` (the pre-SDL command and canvas override), `companion_screen.go`; `scenedump_test.go` pins the option parsing and that every scene, both sizes and unique names are planned; `docs/DEVELOPMENT.md` documents the command. Checked: a headless run (`SDL_VIDEODRIVER=dummy`) wrote 212 PNGs, 106 per size, every one at its size's dimensions with the same scene set, in 62 s. Not checked: the pictures' contents were not reviewed one by one.

- The first pure-leaf packages moved out of `package main` (ARCH-1): `internal/retry` owns bounded HTTP retries and `internal/textutil` owns the byte-preserving lowercase helper, with thin aliases so callers and tests are unchanged. The remaining "leaves" hold shared mutable state, so their split belongs with the ARCH-3/5 refactors rather than a mechanical move; the task is retired in favour of those.

- yt-dlp gets the JavaScript runtime its full format list needs (MED-19): on Windows, JukaHub installs QuickJS-NG v0.18.0 next to its own yt-dlp, pinned by asset name, exact size and SHA-256 taken from the release (`qjs-windows-x86_64.exe` for amd64, `qjs-windows-x86.exe` for x86). The download uses the helper tools' resumable transfer and is checked before the swap; a wrong size or hash never replaces a working runtime, and the old copy is moved aside first and restored if the rename fails. It runs best-effort after the first yt-dlp install and from a new Patch action, which also offers an update for an older or unverified copy; the yt-dlp row and the Component versions line report the runtime's `--version`. With a runtime beside the helper, `streamAttempts` asks yt-dlp's default clients first (they serve the best muxed formats) and keeps android as the fallback; without one the android-first order is unchanged. Backend: `ytdlp_jsruntime.go`, `ytDlpJSRuntimePath` in `ytdownload.go`, `streaming.go`, the Patch action in `patch.go`/`patch_engine.go` and the first-install hook in `core.go`; `ytdlp_jsruntime_test.go` pins the release, proves a wrong SHA-256 and a wrong size are refused without replacing the good copy, parses the version and checks the attempt order both ways. Not checked: a real YouTube extraction with the runtime, and the Patch row was not clicked through (the pinned release asset itself was downloaded by hand and its SHA-256 and `--version` matched).

- Every Go-side extractor now writes through `os.Root` (SEC-1): Piper's tarball, emulator core downloads and their provenance file, staged sync files, restored backups, staged PortMaster files and AndroidPak native libraries are confined to their destination folder, so a symlink planted inside a writable directory cannot redirect a verified file outside it. The 7-Zip-driven path is documented as the external-process exception; PPSSPP and relpack already went through `emuExtractZip`.

- Button sentences now follow the hints' vocabulary (INP-2): every user-facing sentence that names A or B goes through `hintSentence`, so a keyboard reads "Press Enter" where the pad reads "Press A" and the words follow an Accessibility remap. The sweep covers confirm and retry toasts, settings details, empty states and help cards across the apps, Music, Files, Tools, Network, Windows Apps and the boot-lock screens. Backend: `hintsentences_test.go` walks every non-test source file and fails on an unguarded sentence that names A, B, Start or Select, with the physical exceptions listed (chords, the hotseat join prompt, one-handed help, the pad-only remap and controller-test words, and presses read before JukaHub starts); the sweep touches 40 files. Not checked: the drawn keyboard wording on a screen-by-screen pass (the checker asserts the code path, not the pixels).

- Windows pads are recognised before the first controller is opened (INP-9): the pinned community `gamecontrollerdb.txt` (SHA-256 `70215ee7...`) is embedded and loaded at boot, the HIDAPI hints for DualSense, DualShock 4, Switch Pro and 8BitDo are set before `SDL_Init`, and the Controller test has a **Map it** flow that polls the raw joystick, records the twelve menu buttons and appends the mapping to `data/gamecontrollerdb-user.txt`, loaded after the embedded table on the next boot. Backend: `controllerdb.go`, the boot wiring in `main.go`, the recording state in `ctrldiag.go`; `controllerdb_test.go` checks the pin, the mapping line, refusal of an incomplete/duplicate recording, the user file and the recording state machine. Not checked: a real DualSense/DS4/Switch Pro/8BitDo on Windows, and the panel was not clicked through.
- Package main's parsers now have fuzz targets for M3U streams and channels, CUE/GDI sheets, PDF and EPUB text, tar member extraction, xpack manifests, `/proc/bus/input/devices` and the XML config (TEST-8); the weekly job builds the CGO test binary once, runs each target for 30 s and keeps crashing inputs as seeds. Backend: `parsers_fuzz_test.go`, the `fuzz-player` job in `.github/workflows/weekly.yml`. Not checked: the new weekly job has not run in Actions; locally each target also ran 2 s under the mutator, not the weekly 30 s.
- Browser and Chat already release their scene-specific caches when they are left (PERF-11, verified housekeeping): `browserReleaseMemory` and `chatSceneReleaseMemory` run from `completeSceneTransition`, the shared text and shape caches stay. No code change. Not checked: the `JUKAHUB_TEXSTATS=1` drop on a live session.

- Netplay games can be shared as a `jukahub://netplay` link or QR from the panel (GAME-10); the phone companion accepts the link and joins it, a locked room asks for its password on the masked keyboard and passes `netplay_password` in a one-launch `--appendconfig`, and plain RetroArch hosts answering their LAN discovery on UDP 55435 are parsed and listed beside JukaHub rooms. Backend: `netplay_invite.go`, the discovery scan in `netplay_rooms.go`, the panel and vkeyboard wiring in `netplay_ui.go`/`vkeyboard.go`, and the companion event in `companion.go`/`companionui.go`; tests in `netplay_invite_test.go` cover an invite round trip, a crafted RANS announcement, a locked room and the password overlay. Not checked: two real devices, a phone forwarding the link, or a PC running plain RetroArch.

- Groq's voice WAV now streams into the feeder as it arrives, so a first word no longer waits for the whole response (SND-14); the voice-volume slider, the first-word breakdown log and the 400/404 model memory were already in the tree. Backend: `ttsDecodeWAVStream` in `tts_wav.go`, `ttsGroqStream`/`ttsGroqOpen` in `tts_groq.go`, and the streaming sink in `tts_play.go`; `tts_stream_test.go` proves a PCM block reaches the sink before the response ends. Not checked: a real Groq key/voice; Groq's speech model is English-only, so the second-language clause has no voice for the keyboard's German/French/Russian/Greek layouts.

- Solitaire now plays FreeCell as well as Klondike (GAME-23): the Game row in the Start menu switches variants, deals use the published Microsoft numbered generator (deal 1 and 617 are verified card for card), eight face-up columns with four cells and four foundations honour the supermove limit, smart moves use a cell only as a last resort, and statistics are kept per variant in a version-2 save (version-1 files read as Klondike). Tests cover the deals, the move cap, smart-move order, auto-finish and save migration. Not checked: the eight-column layout and cell art on a real handheld.

- Sync can keep encrypted, versioned save snapshots on WebDAV (SYS-19): **Save a snapshot** writes one sealed version and leaves earlier ones, **Restore a snapshot** lists the newest versions, downloads the chosen one and opens the import preview with the snapshot's versions winning, and a wrong passphrase or a damaged file changes nothing. Backend: `webdav_snapshots.go` (`webdavSnapshotUpload`, `webdavSnapshotList`, `webdavSnapshotFetch`, `webdavSnapshotPreview`, `webdavSnapshotRestore`) and the rows in `ssyncui.go`; tests in `webdav_snapshots_test.go` cover upload/list/fetch/restore, an interrupted upload keeping the earlier version, and names that cannot leave the folder. Not checked: a real WebDAV server (the test runs one locally).

- A profile can sign in to its own RetroAchievements account (PROF-2): Settings → RetroAchievements → Sign in for games keeps the login in the profile's own sealed file and each of its RetroArch launches carries it (achievements stay off when it has none); the managed PPSSPP gets `JUKAHUB_PPSSPP_HOME` inside the profile, so its memstick and states do not mix with the owner's, and ports now show the shared-saves notice once. Backend: `profiles_ra.go`, `ppssppProfileHomeEnv` in `ppsspp_resume.go`, the launcher fallback in `ppsspp_managed.go`, the sign-in branch in `raach_signin.go`, and the gate in `ports_library.go`; tests in `profiles_extra_test.go` check the sealed account, the launch values and the profile's PPSSPP home. Not checked: a real RetroArch or PPSSPP launch, or the ports notice on a handheld.

- The builder's Inspector has a **D-pad order** tab: buttons move focusable elements up or down, the order is stored on the elements, exported as each scene's `focusOrder`, and applied by the player's focus graph (older scenes keep the old Y/X order). XML export carries the list too (WEB-3).
- A Community message that is only a picture offers Ask Juka, and Juka gets the picture itself: a Discord link is downloaded to a real file first, and the picture viewer has an Ask Juka chip that sends the picture on screen for both local files and chat images (SYS-21). A video's transcript is uploaded as FLAC, or Opus, when the firmware's ffmpeg has the encoder, falling back to the WAV; the multipart header names the compressed file. Backend: `juka_pictures.go` (`chatAskJukaAboutMessage`, `jukaPictureFromURL`, `imgvAskJuka`), the action in `chatactions.go`, the chip in `imageviewer.go`, and `visionPickSpeechEncoder`/`visionCompressSpeech`/`visionSpeechMIME` in `vision_video.go`; tests in `juka_pictures_test.go` cover a picture-only action, the downloaded bytes/type/name, the encoder choice and the upload MIME. Not checked: a real Discord attachment, the viewer chip on a handheld, or an ffmpeg with FLAC/Opus.

- Download looks can be cancelled by pressing it again while it runs (GAME-6): the row says "Cancelling…", the transfer and the overlay pass stop at the context, and a cancelled run says so instead of reporting a network failure. The Overlay row offers libretro's buildbot `overlays.zip`, with SkyWalker541's Brick pack, when no overlay is found. Backend: `looksDL.cancel`, `looksDownloadCancel`, the context through `looksDownload` and `looksFetchOverlays`'s fallback list, and the download stop in `raTuneOverlayOptions`; tests in `looks_download_test.go` cover the cancel seam, a cancelled transfer and the fallback URL. Not checked: a real buildbot download or a RetroArch launch on a handheld.

- A page's file input opens Files to pick a bounded local file (APP-8): the
  chosen path stays on the control, and sending the form puts the file in the
  multipart body with its base name beside the other fields and the page's
  cookies; a form that is not a multipart POST says so instead of silently
  dropping the file. Backend: the `file` control kind and its `Display` in
  `webpage.go`, the Files pick mode in `webfile_pick.go`, and
  `browserFormNavigationFiles` plus the submit path in `browser.go`; test
  `TestBrowserMultipartFormSendsAFile` serves a local form and upload endpoint
  and checks the filename, bytes, other fields, a cookie sent and one set by
  the upload response. Not checked: a real site's upload endpoint or a file
  picked on a handheld.

- A radio station's Now playing row says "Buffering" until its decoder has
  queued its first sample and shows the station's own ICY `StreamTitle` while
  it plays (MED-10): the Radio directory and the saved stations share that row,
  so both get it; a station without the `icy-metaint` header keeps its name.
  Backend: `radiometa.go` (`radioICYPoll`, `radioICYWatch`), the buffering and
  title fields in `musicNowState`/`musicNow` (`music_transport.go`), and the row
  in `radiodir_ui.go`; tests in `radiometa_test.go` cover a metadata block, a
  stream without the header, the buffering/playing row and the player state
  flipping at the first PCM. Not checked: a real station's ICY stream on a
  handheld (the test serves the metadata from a local server).

- Files unpacks a .7z itself when the archive's coders are ones the reader
  knows (APP-15): Copy, LZMA and LZMA2 with the x86 BCJ, ARM, ARM-Thumb and
  ARM64 branch filters are decoded in-process through the same staging folder,
  `os.Root` writes, space budget, cancellation and CRC checks as the other
  formats; BCJ2, PPMd, AES and unknown coders still fall back to the installed
  7-Zip after the staging folder is cleared. Backend: the stateful x86 BCJ
  inverse filter in `sevenzip.go`, `feExtract7z` in `files_extract_7z.go`, and
  the in-process-then-fallback switch in `files_extract.go`; tests in
  `sevenzip_test.go` decode the 7-Zip-made BCJ `Tools/flash.exe`, and
  `files_extract_test.go` unpacks the fixture end to end and checks every
  file's size and CRC. Not checked: a real 7z with a BCJ2/PPMd/AES coder on a
  handheld (the existing 7-Zip path handles it).

- Button hints name the pad in hand in its own family (INP-3): Settings →
  Controls → Button hints gains "Pad style: Auto / Xbox / PlayStation /
  Nintendo", and pad badges are renamed to ✕ ○ □ △ or Nintendo's swapped
  B/A-Y/X with L/R and ZL/ZR (chords and "Hold …" included), while the
  keyboard vocabulary is untouched; Auto reads the connected controller's SDL
  name. Backend: `hintPadFamily*` and `hintPadStyle*` in `inputhints.go`, the
  row in `inmap_settings.go`; tests in `inputhints_padstyle_test.go` cover the
  three families' badges, the name mapping, the setting and `hintKeyIn` after a
  style change. Not checked: SDL's controller type on hardware (go-sdl2 v0.4.40
  exposes no `GameControllerGetType` wrapper, so Auto maps the controller's
  name), or a real DualSense/Switch pad.

- A RetroArch game's buttons can be remapped one at a time (GAME-4): the game
  options sheet shows a row for each RetroPad button (A, B, X, Y, L/R, L2/R2,
  L3/R3, Select, Start, D-pad) that cycles through every RetroPad button and
  None; the game's own map is stored beside its Buttons/Turbo choices and laid
  over the preset and control layout when the one-launch remap file is
  written, so the existing cleanup and the "never shadow a user's remap" rule
  still hold, and standalone emulators are unchanged. Backend: `gameButtonsMap*`
  in `racontrols_map.go`, the `map` field and merge in `racontrols.go`, the
  rows in `game_options_ui.go`; tests in `racontrols_map_test.go` cover the
  merge and its remap file, the target ladder, the row names and a map-only
  record surviving a reload. Not checked: a real RetroArch launch reading the
  file on a handheld.

- Fuzz seeds for the download resume `Content-Range` parser and the persisted window geometry, so malformed server headers or a hand-edited `jukauser.json` cannot panic startup.

- The FTP server speaks FTPS (NET-15): `AUTH TLS` upgrades the control
  connection before sign-in and `PROT P` puts the passive data channels behind
  TLS, with one self-signed certificate kept in the app data folder so the
  fingerprint a client pinned survives restarts; the Network tools sheet shows
  its SHA-256 and recommends FTPS or SFTP. Backend: `ftp_tls.go`
  (`ftpLoadOrCreateCert`, `ftpCertFingerprint`, `authTLS`), the `AUTH`/`PBSZ`/
  `PROT` commands and TLS data path in `ftp_server.go`, the sheet in
  `nettoolsscreen.go`; tests in `ftp_tls_test.go` cover the upgraded control
  connection with a certificate that matches the sheet's fingerprint, a TLS
  upload and download, `PBSZ`/`PROT` refused before `AUTH TLS` and after
  sign-in, and the certificate's persistence, validity and replacement. Not
  checked: a desktop FTP client (FileZilla and friends) against the handheld,
  or TLS on a real device.

- A split APK's pieces count as one app (AND-18): the store folds
  `split_config.*.apk` files whose manifest names the same package and version
  into the base's row and judges it by the libraries in those pieces, and
  AndroidPak stages the matching split's native libraries with the base's
  manifest and assets. Backend: `androidPakScanZip`, `androidPakSplitPeers`,
  `inspectAndroidPak` and the split-aware staging and memory footprint in
  `androidpak.go`, `apkStoreGroupSplits` and `SplitCount` in
  `apkstore_scan.go`; tests in `androidpak_splits_test.go` cover a base whose
  library lives in its split (inspection and the staged bytes), a split of
  another version being ignored, and the store folding the pieces into one
  addable row while an orphaned piece keeps its own. Not checked: a real App
  Bundle install on a handheld, a split inside an `.apks`/`.xapk` bundle, or a
  split whose manifest omits the version code.

- The Live Builder proves each request with a signature, never the pairing code
  (SEC-19): the browser signs the method, path, body digest, timestamp and a
  one-time nonce with an HMAC-SHA256 keyed by the code; the device refuses a
  replay, an old signature, and a request carrying only the old code header.
  The signature and nonce headers are the only credential on the wire, and the
  builder keeps the code in its own fields. Backend: the WebCrypto signer in
  `builder-device.js`, `liveBuilderRequestMAC`, `checkAuth` and the bounded
  nonce table in `livebuilder.go`; tests in `livebuilder_hmac_test.go` cover a
  signed request with no code header, a replay and a stale timestamp. Not
  checked: a real browser-to-handheld push, a packet capture, or a phone.

- Voice command understands Spanish and asks Whisper for the keyboard's
  language (INP-18): the folded Spanish verbs, volume, mute, time, battery,
  screenshot, Home, Back, music and close-all phrases are translated onto the
  existing English grammar, so English remains the fallback; the transcription
  request now sends `language: "es"` when the current keyboard layout is
  Spanish. Backend: `voiceSpanishEnglish`, `voiceCommandLanguage` in
  `voicecmd_intent.go` and the language field in `voicecmd.go`; tests in
  `voicecmd_lang_test.go` cover the Spanish intents and the multipart language
  field. Not checked: a microphone recording, a live Groq transcription, or a
  Spanish hardware keyboard.

- Notes sync between paired devices and checkboxes render in the reader
  (APP-7): the store now lives in `notes/notes.json` under the data folder,
  which `saveRootsFor` offers to Save Sync as the **JukaHub notes** root; the
  old store beside the app is copied there once and left in place. Task-list
  lines (`- [ ]`, `- [x]`, `* [X]`) draw as `☐`/`☑` glyphs in the reader while
  keeping the same rune width, so the caret still points at the body. Backend:
  `notesDataDir`, `notesStorePath`, `notesMigrateLegacy` and
  `notesCheckboxShown` (notes.go), the root in `savemanager.go`; tests in
  `notes_sync_test.go` cover the glyphs, the store path, the save root and the
  `notes.json` entry in an `ssync` manifest. Not checked: two paired handhelds
  exchanging a real note, or a phone edit after a sync.

- Back returns to the row the player was looking at (SHELL-6): every scene
  remembers `scrollY` and `textBrowserScrollY` when it is left and restores
  them on return, and both the focus and scroll maps are bounded (oldest entry
  evicted first). Backend: `scenememory.go`, the `switchScene` /
  `completeSceneTransition` calls in `core.go`, and `focusPersistMax` in
  `focus.go`; tests in `scenememory_test.go` cover restore, update, eviction and
  the focus bound. Not checked: a real Back press on a handheld.

- A port that stops under BusyBox's sh, because the firmware's Ports launcher
  started it with `/bin/sh`, offers **Try it directly** on its launch card: A
  starts it again under the bash JukaHub supplies and keeps that choice for
  that port alone (`data/ports-direct.txt`), overriding `portLaunchVia` for
  nobody else. The card opens with it focused when the launcher caused the
  error (JH-AN6U7W: OldBits Hub's `export -f`). Backend: `portDirectChosen` /
  `portDirectRemember` (ports_env.go), the button and `launchFailureTryDirect`
  (launch_errors.go), `gameDiagPortOffersDirect` (gamediag_port.go); tests in
  `ports_test.go` cover the per-port store and when the button is offered.
  Not checked: a handheld, or the button on a real screen.

- Standalone emulators save a state when JukaHub closes them for the battery or
  a power off (PWR-12): a library launch through DraStic, Flycast or Mednafen
  turns the emulator's own save-on-exit option on for that launch only, in the
  config its last run read. The user's value is journaled before the edit and
  put back when the game exits or at the next start after a crash; a value the
  player changed during the game is kept. Flycast also gets its auto-load key
  and Mednafen's autosave loads at the next start; DraStic's resume is not
  claimed. Backend: `standalonesave.go`, the format-aware journal in
  `racfgscope.go` and the launch hook in `game_library.go`; tests in
  `standalonesave_test.go` cover the edit, both restores and the kept player
  change. Not checked: a real DraStic, Flycast or Mednafen exit on a handheld.

- PSP SAVEDATA and GameCube GCI saves move with the game in the save handoff
  (LIB-30): the PSP disc ID is read from a PBP, ISO or CISO's PARAM.SFO and
  matches SAVEDATA folders and PPSSPP `.ppst` states; GameCube GCI exports
  match the six-character disc ID, and Dolphin's memory-card folders are save
  roots. Backend: `discids.go`, `savehandoff.go` and `savemanager.go`; tests in
  `discids_test.go` cover the ID readers, the save-name matching and the
  Dolphin root. Not checked: a real PSP or GameCube save handoff between two
  devices.

- Minecraft copies only what the installed port lacks (AND-21): before the
  space check, files already present at the right size and checksum are left
  out, so the port's own ARM libraries and assets are not downloaded over.
  A copy row now says the version's declared size ("about 1.5 GB") before A,
  from the PC's version metadata. Backend: `mcDeclaredSize`,
  `mcPlanKeepOnlyPortLacks` (minecraft_peer.go) and the size on the copy row
  (minecraft_ui.go); tests in `minecraft_copy_test.go` cover the culled plan,
  the declared size in the version list and the row's size. Not checked: a
  copy from a real paired PC into a real PortMaster Minecraft install.

- CPU profiles follow the system and the power source (PWR-6): a launch uses
  the game's own profile first, then its library system's, then the battery or
  charger profile, and finally the global setting; a game's CPU limit still
  wins over all of them. System profiles are set with the custom value
  `powerProfileSystems` (a JSON object or `PSP=performance; GBA=balanced`),
  and the source profiles with `powerProfileOnBattery` / `powerProfileOnCharger`.
  The game options sheet's CPU profile row names the profile in force and where
  it came from ("Auto · Performance (PSP)"). Backend: `powerLaunchSystem`,
  `powerSourceState`, `effectivePowerProfile` and `launchPowerProfileConfig`
  (powerprofile.go), the options row (gameoptions.go, game_options_ui.go);
  tests in `powerprofile_profiles_test.go` cover the precedence, config
  parsing, the row's label and the system profile reaching a launch. Not
  checked: a handheld switching profiles from its real battery/charger state.

- Keyboard settings → Typing → **Wrap around**: Left/Right carry on from the other end of a key row, and Up/Down wrap between the first and last rows. It is off by default, so the old edge behaviour stays; with it off, Up from the first row still moves to the text field.

- Notifications reach the Phone Companion (APP-6): the main page has a
  Notifications card and `/notifications` mirrors the handheld's centre with
  each row's source, priority, age and unread state. A row's action is offered
  only when it is safe from a phone (opening a screen, Downloads, a file, or
  retrying a download); install offers stay on the handheld. The action's
  argument never leaves the device and the request only names the row and the
  kind the page drew. Backend: `companionNotifSnapshot`, the `/notifications`
  page and `/api/notifications` handlers (companion_notifications.go), route
  registration and the card (companion.go); tests in
  `companion_notifications_test.go` cover the list, the safe-action allowlist,
  refusal of an install or a stale kind, main-thread dispatch, the page and
  the PIN requirement. Not checked: the page in a phone browser or an action
  against a live handheld.

- Privacy & data tells everything that uses the network and exports the user's
  files (SEC-11): the Settings section appends a read-only row for each of 24
  network surfaces — updates, emulator and package downloads, artwork, weather,
  the browser, media servers, cloud and device sync, RomM, RetroAchievements,
  the Phone Companion, Remote Play, Steam, Smart Home, the assistant, mail,
  chat, diagnostics, reports, netplay, file servers, VPN and community feeds —
  saying what leaves the device, where it goes and whether it is on. "Export my
  data" writes a zip with every backup category, whole plugin folders and the
  game saves, off the render thread, and reports where it landed. Backend:
  `privacyNetworkFeatures`/`privacyNetworkRows` and `privacyExportData`
  (privacy.go), the Privacy & data rows (setmodel.go); tests in
  `privacy_test.go` cover the inventory, its Settings wiring and the exported
  zip's verified contents. Not checked: the section's rendering on a device
  screen or the completion toast after a real export.

- The music library has Tracks and Folders shelves (MED-15): Tracks lists every
  song in a numeric-aware title order, Folders lists the directories that hold
  songs and opens one into its own track list, and Y (or Search) opens the
  on-screen keyboard to filter title, artist and album. Playing from Tracks or
  a folder plays the visible list, so a search plays only its matches. Backend:
  `musicShelfBuildRows`, `musicShelfTracksAll`, `musicShelfFolders` and
  `musicNaturalLess` (music_shelf.go), `musicShelfPlayRows`; tests in
  `music_shelf_test.go` cover ordering, folders, search and a 2,000-track
  library. Not checked: the seven shelves and the search keyboard on a device
  screen.

- Game Lab setups move between a handheld and a phone (LIB-31): Share writes
  the profile as before and now opens a QR for the companion's Game Lab page,
  where the exported JSON can be downloaded; the page's upload checks the
  64 KB cap and the Game Lab schema, then stores a re-marshalled profile in
  `game-lab/import` for the game's Shared setups list. Backend:
  `gameLabShareQR` (gamelab_share.go), the `/gamelab` page and `/api/game-lab`
  handlers (companion_gamelab.go), route registration (companion.go); tests in
  `companion_gamelab_test.go` cover the QR URL, list and download, traversal
  refusal, upload validation, duplicate naming and the size cap. Not checked:
  scanning the QR or uploading from a phone browser.

- The screenshot gallery steps between games (MED-5): the capture organizer
  hands the viewer one section per game (JukaHub's `game-<title>_<time>` names
  and RetroArch's `<title> - <time>` names, anything else under "Other"), and
  L1/R1 in the viewer move to the previous or next game while L2/R2 keep
  walking the current game's pictures. A folder with no sections keeps L1/R1
  for zoom. Backend: `imgvGameGroup` and `imgvGroupStep` (imageviewer.go),
  `captureOrganizerViewPicture` (captureorganizer_ui.go). Not checked: pad
  input on hardware.

- The tip of the day is a real Home control (SHELL-9): Down from any card in
  the last row reaches it and Up from the power button returns to it; A (or a
  click/tap) opens the CONTROLS.md section it names and X hides it for the day.
  The stop exists only while the line is drawn, and `homeTipHiddenDay` is now
  registered as runtime bookkeeping so the settings reference does not offer
  it. Backend: `HomeFocusTip` and `homeRowAboveTip` (homefocus.go),
  `homeTipVisible`/`homeTipFocusable` (helpdoc.go), the Home actions (home.go).

- Live ranges follow the document in the web DOM (APP-12): every Range is
  registered on its document and its boundaries move on insert, remove,
  `replaceData`, `splitText` and `normalize` as the DOM standard says, with a
  boundary inside a removed subtree moving to the removed node's parent. A
  jsdom comparison in `tests/web/webdom_dom.test.mjs` covers each mutation.

- Recordings are finished media (MED-18): trimming tries a stream copy first
  (H.264 stays H.264, the original quality and speed intact) and falls back to
  a re-encode when the container or codec cannot carry it; the original stays
  until the copy is complete. The organizer's list now shows each clip's
  length beside its size once ffprobe has read it, and Delete asks for a second
  press within six seconds before removing a recording. Backend:
  `captureTrimRun`, `captureDeleteRecording`, `captureRecordingMeta`
  (captureorganizer.go), the sheet's Delete button (captureorganizer_ui.go).
  Not checked: the delete button on hardware.

- Plugins have a versioned starting point (APP-2): `JukaHub --new-plugin
  <name>` writes `plugins/<name>/` with a `schemaVersion` 1 manifest, a POSIX
  sh entry and a README, without overwriting an existing folder; a newer
  manifest schema is listed as a problem instead of being half-read. The
  manifest's permission names are documented, and `examples/hello-plugin/` is
  a complete copyable sample. Backend: `newPluginScaffold` and
  `plugSchemaProblem` (pluginscaffold.go), the loader check (plugins.go),
  `docs/PLUGINS.md`. Not checked: the generated plugin on a handheld.

- The log ring and slog handler live in `internal/logx` (ARCH-2), with the
  app's redaction, warning file and Debug-logging switch wired in from
  `logging.go`; `logDebug`/`logInfo`/`logWarn`/`logError` are aliases to the
  package's entry points and every call site is unchanged. The ring keeps the
  same line and byte caps, append marks and snapshots the Logs screen reads.

- Version history says how each version started here (REL-17): the running
  build's head line and every saved version's row carry the record
  `startcheck.go` and `updrescue.go` keep in `versions/` — "Started fine on
  this Smart Pro" or "Didn't start on this Smart Pro — not offered again" —
  with a date only when the clock was plausible. Backend: `uhistStartNote` and
  `uhistStartLine` (uhist.go), the head line and rows (upch_ui.go).

- The music player's artwork-tile bars follow the real audio spectrum (MED-3):
  `musicUpdateVisualizer` reads the FFT bands of the queued PCM
  (`musicVizBars`/`musicScopeRead`, musicviz.go) and falls back to the drawn
  waves only until audio reaches the device. Not checked: device audio output.

- The pad's Guide button can be the voice orb on Windows (INP-22). Settings →
  Controls → **Guide button: voice** is off until chosen, because Windows Game
  Bar may take Guide first; the row says so, and `docs/CONTROLS.md` explains
  the caveat. On a handheld the existing Menu-button switch is unchanged.

- WestonPack is fetched from the PortMaster-New commit that last changed the
  image, not the moving `main` branch, and its pinned SHA-256 and size are
  checked before the image is mounted or unpacked (APP-19). A changed or
  truncated download is refused with the existing "unverified" message.

- Start with Windows without a console flash (DESK-7): the setting now writes
  `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, value `JukaHub`,
  which starts the GUI executable directly; an older Startup folder
  `JukaHub.cmd` is removed when the setting is changed. The release build is a
  Windows GUI-subsystem executable, so logon opens no console at all.

- Plex (MED-40): a Plex account signs in with the plex.tv/link PIN flow, the
  handheld picks a home-network server connection before a relay, and Media ›
  Movies & TV lists On Deck, Movies and TV shows. An 8-bit H.264/MPEG-4 file up
  to 1080p plays directly; other files use Plex's universal 720p H.264/AAC
  transcode. Playback is reported on Plex's timeline (every 30 seconds and on
  stop) so Continue Watching keeps the place, the transcode is stopped with the
  player, and the token stays encrypted and inside the loopback proxy. Backend:
  plex.go, musicPlexConf (musicsrc.go), /plexv, /plexh and /plexi routes
  (musicproxy.go), Plex rows and cards (media_movies.go), timeline dispatch
  (musicscrobble.go). Not checked: a real Plex server and device playback.

- WebP, second round (MED-38): a local .webp now draws in Chat on the stock
  firmware through the card's ffmpeg (decodeImageRGBA falls back to
  webpDecodeBytes when Go has no decoder), and decodeLibraryArt uses the ffmpeg
  fallback for .webp covers so a converted cover shows without a library
  refresh. Backend: webpDecodeBytes (webpdecode.go), decodeImageRGBA (bounded.go),
  decodeLibraryArt (game_library_ui.go). Not checked: a real TrimUI with ffmpeg
  and the library refresh path on device.

- Audiobook chapters, second round (MED-39): both music layouts now list a
  chaptered file's chapters; Up/Down moves the selection and A, a click or a
  tap starts the chosen chapter; the Audiobooks shelf counts a probed file's
  chapters. Backend: renderMusicChapterRows (audiobook_chapters.go),
  musicPlayChapter/musicChapters, row click and key/pad handling (musicplayer.go),
  renderMusicStockOS (musicskins.go), musicShelfBuildRows/musicShelfRefresh
  (music_shelf.go). Not checked: device rendering of the StockOS chapter list.

- HTML mail through the browser engine (MAIL-4): a message with an HTML part
  opens in the reader through the browser engine (parseWebPage) with remote
  images off by default and one "Show images" press, scripts stripped, links
  opening in the Browser, and the plain-text view one press away. Backend:
  mailBody.HTML/FromHTML (mail_mime.go), mailSafeHTML, mailRenderHTMLReader,
  readHTML/showImages toggles (mail_ui.go). Not checked: rendering on device.

- Per-game environment variables (GAME-13): a game's options carry validated,
  bounded environment variables that the launch merges into RetroArch's and
  standalone emulators' environments; options re-attach on rename/move; an empty
  override changes nothing. Backend: `parseGameEnv`/`validateGameEnv` in
  `gameoptions.go`, launch wiring in `game_library.go`. Not checked: the options
  sheet row (UI not added).

- Package integrity (REL-14): a package counts as installed only while at least
  one of its managed files still exists; a record whose files are all gone shows
  as "files missing" with Reinstall and Forget. Backend: IsPackageInstalled /
  PackageFilesMissing (patch_repo.go); UI: patch.go row + pkg: menu + confirm-forget.
  Not checked: visual rendering of the "files missing" row.

- Calendars that write back (MAIL-2): CalDAV PUT/DELETE of a VEVENT with
  If-Match/If-None-Match (412 conflict → reload) plus Microsoft Graph
  create/update/delete (Calendars.ReadWrite scope, If-Match on update/delete,
  412 conflict). A/D keys in the clock's calendar add on the selected day and
  delete the picked event. Tests: TestCalDAVPutCreateUpdateConflictDelete and
  TestCalDAVReadOnlyRefusesWrites pass against a loopback TLS CalDAV server.
  Not checked: a real CalDAV or Microsoft Graph server; only the loopback
  server was used, and the Graph path is compile-checked + vet-clean only.

- Push mail with IMAP IDLE (MAIL-3): one connection per enabled account waits
  in IDLE while the app is in the foreground, re-armed every 25 minutes, dropped
  when the app sleeps or the screen goes off and restored on wake; a new
  message syncs and notifies within a second. A server that does not advertise
  IDLE, a background app, a sleep or a failing connection all fall back to the
  existing poll loop. Tests: `player/mail_idle_test.go` exercises the real
  `mailIdleSession` path against a loopback TLS IMAP server (handshake, LOGIN,
  EXAMINE, IDLE with `+`, pushed EXISTS, DONE and LOGOUT): notification within
  506 µs of the server's EXISTS, renewal after 200 ms, the no-IDLE fallback,
  and the sleep/wake drop-and-restore with two connections for one account.
  Not checked: a real IMAP server's IDLE; only the loopback server was used.

- Playtime you can trust (LIB-13): `playtime.json` of its own (moved out of
  `jukauser.json`, old key taken across once then deleted), a session log in
  `playtime-sessions.json` keyed by the ROM's content hash, bounded to 5,000
  records and 400 days, Wrapped over 53 weeks, and CSV/HTML export on the
  Playtime screen's Stats tab (X). Tests: `player/playtime_store_test.go`.
  Measured 1.0 ms / 5 allocs per finished session at the log's cap
  (`BenchmarkPlaytimeSessionNote`). Not checked: the drawn heatmap and the
  export toast — no display on this host.
- The handheld no longer offers a core a faster emulator already covers
- Collections that build themselves, and the Games library lists them too
- Dirty-frame presentation: an unchanged screen is no longer drawn
- A port that needs your game files says exactly where they go
- Tests for the three paths the cut left uncovered
- Windows: no console window, and a real error log
- Browser: WOFF2 web fonts, every kind of CSS gradient, and LAN pages' scripts reach the LAN
- Browser: gradients at their real angle and radial gradients; widths in `calc(100% - …)`; scripts see the site's linked stylesheets
- Every emulator JukaHub sets up now updates by itself, and the handheld offers only emulators that run on it
- Browser: pages appear sooner, then complete in place, and the Smart Pro paints them on its GPU
- AmneziaWG 3.0 and 3.1
- The Browser sets pages in their own fonts, icon fonts included
- A launch that fails files its own bug report
- CPU frequency set by hand
- Notes: typing on a handheld, notes as files, and your notes on the phone
- QR maker saves its code as a picture
- Wallpapers for the themes
- Wine test: a Windows program built into JukaHub
- Video memory (VRAM) in Settings
- A Smart Home tab, set up from the handheld or the phone
- Windows notices a network change made outside JukaHub
- Three more architecture decision records
- Azahar installs on a Windows PC like the other emulators
- In-game indicators, and the game's CPU profile from the in-game menu
- Notifications you can act on, kept across restarts, toasts that wait their turn
- Commands in Home search
- Ghost Challenges
- Japanese, Korean and Chinese (Simplified)
- Screen Share: the TV hears the handheld and plays it
- Universal instant resume: any game comes back where it was after a power off or a flat battery
- PSP games resume exactly in JukaHub's own PPSSPP build
- Xbox and PSP games JukaHub closes for are covered at low battery too
- Boot animation: pick several
- Sync: one page and one QR code for every place your saves follow
- VPN: AmneziaWG configurations connect
- Settings › General › Weather location
- Browser: videos, songs and live streams play from web pages
- Media: Movies & TV
- Tools: search, pins and five quick tools
- The browser on the Smart Pro S, and faster on every TrimUI
- Faster game starts
- Library theme: Home as a media library's front room
- Emulators offers only the cores that load on this TrimUI, and JukaHub's glibc is ready before they need it
- RetroArch for a card that has none, on JukaHub's glibc
- Faster menus: the CPU speeds up the moment you press
- The music player has everything UIPod has
- More speed for heavy games
- Silent boot: the bootloader starts Linux quietly
- A quieter, quicker start on the stock firmware
- GameCube, Wii, PS2 and Xbox on every TrimUI model
- CPU boost in games, and a heat guard on every TrimUI
- Emulator speed, per console, and a wider Heavy-game boost
- Pads: a 64-pad sample sequencer
- Windows Apps downloads a program to try Wine with
- Fast forward keeps the speed you pick in RetroArch
- The text editor colours code, and a hex editor opens any file
- The browser draws pages closer to a real browser
- GameCube speed
- Audit toolkit: eight more tools that install on the Smart Pro
- Quick menu, game art, colours, Home views, Device Sync and more
- Quick menu
- "Turning on Wi-Fi…" and "Turning on Bluetooth…"
- Game art settings and the Artwork Manager
- Colours of your own
- Tabs Home: Backdrop and Minimal views, a Tools tab, pinned games
- Home dashboard
- NextUI collections
- Device Sync
- Game Boy link cable and the GBA wireless adapter over Wi-Fi
- Netplay for up to four players
- Audio and subtitle tracks in videos
- Lyrics inside songs and a radio directory
- Pictures, two panes and play records
- Quick settings in games
- Launch scripts and screenshots for scripts
- Safe power off
- Awake on USB, a stock-system check and a Developer page
- Fast-forward speed, light N64 graphics and one button layout
- Library layouts, in-game hotkeys, battery warnings, music, play time and .7z games
- Cover Flow and Cube library views
- Games start sooner
- In-game hotkeys
- Battery warnings you can set
- Menu + volume sets the brightness
- Battery level on the lights
- Tidy the Music folder
- Every audiobook keeps its own listening speed
- Music from inside a game
- Audio channels: Stereo, Mono, Mono left or Mono right
- Play time by game
- Games in .7z archives
- More box art
- Your own overlays
- Left stick as D-pad, per console
- Phone Companion: updates, logs and folders that ask first
- Tidy the card at start
- Servers, sharing, widescreen, discs and look packs
- VNC server: see and control the handheld from any VNC app
- Telnet server
- SMB share: the SD card as a Windows or Mac network drive
- Tailscale built in: reach the handheld from anywhere
- Syncthing beyond saves
- PlayStation analog controller
- Widescreen (16:9)
- CUE generator
- Look packs, console icon packs and console names
- Start on tab and a power-off picture
- Achievement options, hotkeys, game translation, Kid mode, idle and lights
- RetroAchievements in games
- Custom RetroArch hotkeys and aspect ratio, per console and per game
- Translate the game screen
- Kid mode and Kiosk mode
- The FN switch, Silky lights and GPU boost
- Idle in games, idle hooks and the battery in games
- Card check and a WebDAV share
- Automatic collections and two game idle screens
- Offline achievements, USB storage, keys, power settings and five more consoles
- Offline RetroAchievements
- USB storage mode
- In-game menu entries, Start in and Hold Menu
- Brick F1 / F2 keys, the Smart Pro S Home key and D-pad as stick
- Power, battery and lights
- Stock firmware, card space, emulator versions and Tasks
- New consoles and a smarter name sort
- PlayStation 2 on the TrimUI handhelds
- Ports without PortMaster's app
- PortMaster installs and updates itself
- Tested on this device
- Your progress is safe — and JukaHub shows it
- A low battery shortens the sleep
- In-game saves reach the card every 10 seconds
- Updates fix themselves
- Device check
- Covers for the arcade games
- Open with and default apps
- App Center
- Interactive Terminal
- Light-gun mode
- CHIP-8 player and Get CHIP-8 games
- WASM-4 games and Get WASM-4 carts
- Retro soundtrack player
- TV mode
- Game Boy Printer scrapbook
- USB controller
- Controller Mode
- Record the screen
- Open with KOReader
- Send whole folders from the phone
- Move to a new SD card
- Profiles for a shared handheld, and Guest
- Never lose a session in standalone emulators
- Spoken navigation
- Big game cards open at once
- Games on a home network drive
- Voice tab in Chat: a free voice room, one click, nothing to sign up for
- Everyday apps: Tasks, Voice Memos, Paint, Stopwatch, Solitaire and Create ZIP
- Party Mode: Guess the Game
- Game Ready
- More on a game's page
- ScummVM and DOS shelves
- Per-game control layouts
- Game manuals
- Game Lab
- Save handoff
- TIC-80 and RPG Maker in Get Homebrew
- Nintendo 3DS on Windows with Azahar
- GameCube and Wii on the TrimUI handhelds
- Java programs
- J2ME phone games
- Godot games on the handheld, through the TrimUI Smart Pro Godot port
- Xbox boost: the whole handheld for an Xbox game or stream
- hakuX installs itself on the Smart Pro and plays Xbox games from Games
- Python and Perl arrive by themselves for the Audit toolkit
- Legible reading font downloads a readable face by itself
- Memory is freed by itself so the offline AI starts
- Extra memory (swap) on 1 GB handhelds
- RetroArch on JukaHub's glibc 2.39, so the newest cores install and run
- Internet radio on the idle screen when the card has no music
- A look for every console, chosen for you
- Get Homebrew: new games from itch.io
- Game Boy Color games on the Game Boy shelf play in color
- Multi-disc games become one game by themselves, with a Disc row
- More in the ROM manager
- Game buttons and turbo
- Cheats in the in-game menu
- Letter scrubbing in the Games library
- Menu colour
- JukaHub's own booter, and Home from the moment the Smart Pro powers on
- Select + R1 takes a screenshot in a game
- Boot prefetch
- Home's first frame comes ready from the last start
- JukaHub OS shows Home almost at once when it boots
- JukaHub reaches Home sooner, and the log says where the boot went
- Console look: Pixel names and Pixel cards
- Drop games, covers and music from any browser, and each file goes where it belongs
- Browser over USB
- Rename file, Remove cover and Delete game
- Covers from gameplay
- DNS changer
- Linux packages: apt for the TrimUI
- Get more cores
- Google Drive sign-in you can set up from your phone, and WebDAV save sync
- A new core build is on probation until a game runs
- Packages: Run installed apps
- Quick Settings: Tiles, Compact and List layouts, and L2 to edit it
- Every emulator a console has, offered when its game starts
- Touch screens work outside the keyboard, and the Tabs Home takes swipes
- The manual on the device, and a tip a day
- Update channels: Stable and Beta
- JukaHub's PPSSPP signs in to RetroAchievements with your account
- Update the Windows app runtime from its setup page
- Choose a game's cover, and the name its covers are found by
- Chapters inside one audiobook file
- Auto power off after sleep: 15 minutes to 48 hours, NextUI games too
- Factory reset
- Install an update when it suits you
- Listening history in Music
- Daily challenge
- Passwords for encrypted archives
- PC streaming: JukaHub's own Moonlight client, made for Vibepollo
- PC streaming on the Smart Pro: Check this handheld, Auto quality, CPU and Wi-Fi for the stream
- JukaHub's PPSSPP: Update all and Go back
- Xbox Remote Play and Steam in Start → Games
- AndroidRT: the surface probe measures SDL, and GLES comes from beside libEGL
- Settings → Display: the screen in one place
- Hotspot
- Fonts you can download
- Emulator upgrades are easier to spot
- Device release walk
- Goodbye and greetings said in your name
- Voice orb: a size bigger, and "Type instead"
- Ports Store
- Cloud Gaming: Xbox Cloud Gaming (Game Pass) and GeForce NOW
- Steam: more of your games play, in more setups
- Email and calendar
- Pick up and play: sleep that lasts, Syncthing, a USB DAC player, NextUI in place
- USB file transfer
- Emulation settings, cheats, the game switcher, display and lights
- Driver update for all four TrimUI handhelds
- Native PICO-8, a new Home look, full setting descriptions and more covers
- Voice unlock for the startup lock
- USB & OTG tools
- Battery calibration
- Community themes update over the air
- Google Drive save sync, built in
- RomM saves sync by themselves
- PortMaster that behaves like on the firmware
- Juka AI with device tools
- Command Deck: run common commands without typing
- Travel lock: the FN switch holds the power button
- RetroAchievements and RomM from your phone; pairing code in the Start menu
- Useful plugins instead of toys
- Automatic CPU speed
- The Tabs Home (JukaOS v2)
- Games, Favourites and Collections on the Tabs Home
- Boot animation styles
- Bluetooth that behaves like a phone's
- The recommended emulator for each console
- Natural offline voice for TrimUI handhelds
- Hold Select + Start for three seconds to end a stuck game
- JukaHub OS SD-card image for the Smart Pro (experimental, not yet boot-tested)
- JukaHub OS
- JukaHub OS package
- Startup lock
- Close all apps & games
- The stick lights react to Juka
- Xbox One Style
- Switch 2 Style is now the console's home screen
- PS5 Style is now the console's welcome hub; the old look is PS4 Style
- Wi-Fi, Bluetooth and Power tiles you can pin to Home
- Focus bounce on every screen, on the Smart Pro too, with a setting
- Which emulator? when several can play a game
- X1: Xbox Remote Play next to PS4 and PS5
- Realistic glass (Settings → Display & theme → Glass)
- Consoles and Experience tabs in Theme presets
- Simpler Settings
- Juka can see the screen
- Minecraft (Start → Games → Minecraft)
- "Hey Juka" wake word (Smart Pro)
- The voice assistant changes settings
- Spatial audio for every game and app
- The chat's paperclip is selectable
- Start sends from the on-screen keyboard
- Console-style themes
- Stick lights: Smooth effect
- R2 steps the liquid background, on any screen
- Voice orb: "Speed up by providing a Groq key"
- Home's focus highlight bounces between buttons
- The Synth in the Games library, and covers for the built-in games
- Stick lights that react to your voice
- Stick lights have their own page in Settings
- Screenshots flash and show what they caught
- Hold Menu for a screenshot, anywhere — in a game too
- Notifications during videos (Settings → Media), off by default
- Videos that have to be downloaded first can download in the background
- JukaHub builds its own PPSSPP for the Smart Pro and Brick
- Unread chat badge on Home
- Liquid background switch in the Start menu
- Background music
- The boot and the shutdown greet you by name
- Arrange the top bar
- Steam library in Apps
- PS4 / PS5 controllers over Bluetooth in Remote Play
- Save slots in the in-game menu
- Automatic save with a previous copy
- Sleep on the power button, and in the in-game menu
- Game diagnosis
- Video filters for RetroArch games
- CPU profile per game
- Interface language
- Synth: a pocket groovebox
- Ideas from Mosaik CFW (TrimUI Smart Pro / Brick Pro)
- Netplay: rooms on your Wi-Fi and online play
- In-game menu: hold Select + L2 to leave any game
- Paste the Groq key from your phone
- L2 edits Home
- Resize any Home tile, on square cells
- The game assistant is on out of the box, and talks back
- Set the date and time by hand
- Bluetooth in every top bar
- Connect or disconnect a Bluetooth device with one press
- Bluetooth starts itself when the firmware left it stopped
- The system's own Bluetooth settings, one press from JukaHub on a PC
- The APK Store is one press from Packages
- Juka talks
- Teach the voice assistant your own words
- Emulators and their menus by voice
- Ask Juka about the game you're playing
- Juka looks at pictures and videos
- R2 is the voice typing button
- JukaHub shows how much memory it uses
- Quick Settings opens the Bluetooth page
- The Smart Home Tailscale row names the device's address and its peers
- Customized built-in elements work in the web DOM
- A typed console address is listed while it pairs
- Fuzz tests for the updater's decoders
- The D-pad reachability check is a test now
- More console folders in the game library
- Windows programs on the Smart Pro
- WestonPack puts Windows programs on the handheld's screen
- The pad is a mouse and keyboard in Windows programs
- Windows Apps on Windows
- AndroidRT ships with JukaHub
- Android games in the Games Library (AND-16)
- Xbox 360 on Windows
- xemu sets itself up
- Emulator updates keep everything JukaHub installed current
- CI builds AndroidRT for the handheld
- CI builds a Box64 for the handheld
- The static checker ships with the repo
- A broken doc link fails `make check`
- A VPN for the whole device
- Each screen names itself once
- One five-step type scale
- A legible reading font
- Switch access
- A magnifier that follows the focus
- Accessibility is a Settings section
- Adjustable timing and sticky chords
- Audio access and readable captions
- The weekly weather card now brings each forecast to life
- An old video finishing no longer clears a newer play
- Liquid background animates as soon as it is enabled
- A guessed protected value always counts as a change in Live Builder
- A waiting Live Builder design restores secrets as they are at approval time
- A kept value inside a list is restored only into the list it came from
- Held keys act once, except where holding means moving or editing
- yt-dlp search commands are allowlisted
- Bold text uses Inter SemiBold everywhere
- Reduce Transparency and Increase Contrast work on every screen
- A backup carries the handheld's time zone
- Books remember where you left them
- Quiet Mode in Quick Settings
- PS Remote Play gets ready by itself, and the phone can send the PSN Account-ID
- Optional daily game limits and break reminders
- Patch can update yt-dlp on demand
- 285 more trophies — 386 in all
- The phone companion keeps the handheld's screen at the top
- Enter the Groq API key from your phone
- The voice orb: press Menu and talk
- Eight new themed Total conversions
- Six new palettes and six complete Home conversions
- Four new palettes and four complete Home conversions
- Theme authors have a complete file reference
- Spatial audio is one step away in Quick Settings
- PS Remote Play installs its own helpers
- Trophies in the top bar
- Bug reports in one press, no typing
- APK Store: which Android games this handheld might run, in one screen
- Voice command: say what to open
- Spatial audio (virtual surround)
- Spatial audio in RetroArch games
- The backdrop can be water
- Animated wallpapers
- The wallpaper picker, redone
- Screen Share: the Smart Pro's missing HDMI port, in a browser
- Report a bug sends the report from the device
- Save a video, or just its sound, from the player
- Downloaded videos come with their subtitles
- Emulator cores now update by themselves
- A core build that cannot run on this firmware is never installed
- PSP games can run JukaHub's own, current PPSSPP on the handheld, and the Emulators page says which PPSSPP plays them
- Mouse mode: hold Select + L1 for a pointer anywhere in JukaHub
- Mouse in games and apps (TrimUI, opt-in)
- Sign in with PlayStation to pair a PS5 or PS4: no more hunting for the Base64 Account-ID
- Sites the reader can't show open in WPE Browser on the handheld
- The Browser blocks far more ads and trackers, and says how many
- Box art finds itself
- RetroArch has a tile on the handheld's Emulators page, and core rows lead to their games
- Booting into JukaHub looks like an operating system starting
- A JukaHub boot logo for the TrimUI firmware
- A brightness button beside the volume button
- The Browser fills the screen, and Select opens a menu with everything
- Home can be a carousel, or widgets you arrange
- Files extracts archives
- The Games Library opens without walking the card on the render thread
- The library remembers how you like to browse
- Plugin ROM formats reach the library
- Settings search opens the exact row
- The Browser runs page JavaScript against a real document
- Settings → Browser → JavaScript
- Send files in chat
- Light & dark by time of day
- JukaHub starts with your TrimUI
- Plugins do something when you switch them on
- Choose the browser's search engine and home page
- Stick calibration and dead zones
- Virtual cursor on the right stick
- Screenshot mode, for pictures you can publish
- M3U8 playlists go both ways
- Settings → Date & time
- A time-zone picker on the handheld
- The clock sets itself from the network
- JukaHub saves a crash report and offers it at the next start
- The recovery chord opens a recovery card
- Three failed starts in a row start safe mode by themselves
- A healthy start keeps the settings it started with
- Roll back a package
- Save states made with another core build are flagged
- See who is connected to FTP and SFTP
- Android games can present through the firmware's own SDL2
- Hints follow Accessibility's button remaps
- Sentences that name a button speak the hints' words
- A volume button in the top-right corner
- The Home pairing code is a control
- yt-dlp keeps itself up to date
- Wake your PS4 or PS5 from the handheld
- Pair Bluetooth controllers and headphones in JukaHub
- Remote Play uses every controller, including one connected mid-stream
- PS Remote Play maps every DualSense input
- The Remote Play stream has an on-screen display
- A PlayStation login passcode no longer ends the stream
- PS Remote Play from another network
- Stream settings and console options in PS Remote Play
- Remote Play says how a stream ended
- Battery time left
- Host tests for the Remote Play helper
- YouTube links in the browser play in Media
- The power button is back on Home
- Hints name the keys you actually have
- F10 opens the Start menu from the keyboard,
- F1 shows the keys for the screen you are on
- Startup and shutdown chimes
- Xbox on the Smart Pro, through hakuX
- AndroidRT grows a Java side
- A UX review
- Screens that need the internet say so before the press
- A ringing alarm takes over the screen
- Community theme library
- The web gallery reads a shared community index
- Continue now includes podcasts
- Saved playlists for music
- In-game OSD presets
- Box art finds more of your library
- A 12-hour clock, if you want one
- The web builder ships its own fonts
- The design check lints for the handheld panel
- The idle screen can take its own backdrop photo away
- The Benchmark screen's Run button says it is running
- Picture and video thumbnails in Files
- A playback queue: results can be lined up, and each one starts when the last finishes
- Vibration strength: Soft, Normal or Strong
- Box art for ROM names that do not match the reference title
- Files is a file manager, and it moves files between two consoles
- The lock-screen image can be cleared again, and clearing it never touches the photo
- The Wi-Fi diagnostics sheet can be copied, and it is in the support bundle
- Podcasts are a subscription library, not a URL box
- The reader opens EPUB books, and PDF pages are page-accurate
- An LED Style panel for mode, effect, colour and brightness
- Favorites is a library, not a flat list of links
- Files can keep the picture it opens as the lock-screen image
- The Streams button opens a menu that can always start content
- Earned badges show their unlock date
- Playtime has 100 badges on a page that scrolls, earned badges first
- About now shows the device identification evidence, not just the log
- A Wi-Fi diagnostics sheet, for a handheld that cannot connect and has no shell
- Playtime now answers "have I been consistent?" instead of "what did I use?"
- The Wi-Fi picker now works on Windows
- A persistent activity strip now shows background work on every scene
- Frame cost is now measured on the device instead of inferred from a desktop
- The Quality row now says what the stream actually got
- A long chat and browser session is now measured, not assumed
- The scene-navigation memory harness now measures the shipping ceilings for every cache it prints, not just box art
- An emulator update can be rolled back from the Emulators page
- Every texture and byte cache is now bounded in bytes, not just entries
- The Emulators page installs emulators, not just lists them
- The browser can fill in and send a form
- One page header across every screen
- The browser remembers where you were reading
- Text zoom in the browser
- A zoom chip on the browser toolbar
- The named Power Mode is now in the Accessibility panel
- Dropping a file on the window plays it (desktop)
- Podcast feeds survive an offline boot
- A bounded image-decode pool and a general semaphore
- A finger-sized hit area for compact controls
- The web builder stamps `schemaVersion`
- The builder's canvas now draws the shipped design the way the device does
- Every tool screen draws the app's top bar
- The top-bar calendar is a month view you can page through
- `render_bench_test.go` also benches a config-driven page
- The diagnostics bundle carries the cookie session's date and retention window
- Each site's row in the saved-cookie picker carries its own session start
- The Games Library header carries the clip count, the same figure Settings reports
- Pressing an installed package row offers Remove or Reinstall instead of running Install again
- The Settings cookie row says when the saved session was first stored
- The Video snaps row says how many games on the card actually have a clip
- The Browser can forget one site's cookies instead of the whole jar
- The Package Manager list marks what is already on the card
- Clearing the saved browser session is one press from Settings
- Every page resolves D-pad direction the way its arrows were drawn
- Video snaps can be switched off from Settings
- The first-run tour and the controller legend now point at the Toolbox and Security & trust pages
- Three network scanners in the Toolbox, behind a one-time prompt
- Saved browser cookies can expire on their own
- The Settings row for the screensaver timeout now renders its value
- The Browser toolbar now says how many saved cookies are on the card
- The Games Library can play a video snap for the focused game
- The Browser keeps a session across a relaunch
- The Wi-Fi meter in the status corner now tells the truth about a missing link
- The Browser reads more of the CSS real sheets are written in, and draws the parts it read correctly
- The Settings menu is a launcher page, the same treatment the Tools menu got
- Two shared components, and the three screens that were drawing them by hand moved onto them
- CSS gradients in the text-browser are painted as real multi-stop ramps
- A SCROLL / LINKS chip in the web browser's toolbar
- Per-button remapping in the Accessibility panel
- Hold-to-repeat on the D-pad outside the on-screen keyboard
- More of the CSS a real page ships, in the text browser: `line-height` (unitless, percentage and length), `border-radius`, `opacity`, gradients…
- Cookies in the text browser
- A Recordings screen for the captures an emulator writes
- Conditional requests for the shared fetchers: `httpcache.go` keeps the last successful body next to its ETag / Last-Modified (bounded at 64 URLs and…
- One-file support export: Patch → Export diagnostics now writes the redacted report *and* the last few hundred log lines to…
- Architecture decision records: [docs/adr/](docs/adr/) now holds the decisions other code has to live with, with the process itself…
- A documentation link check in the test suite (`player/docs_links_test.go`): every relative Markdown link in the checkout must resolve, so a renamed…
- Component versions in Patch (and in the diagnostics report): a new row lists the running app, launcher script, design config, helper tools and…
- A real button-remapping layer
- LED policies: the LED sync is no longer audio-only
- LAN Play has a switch
- Controller legend ([player/controlslegend.go](player/controlslegend.go)): a first-run card that appears once the setup tour is completed, and stays…
- AndroidPak loader wiring for a real NDK APK's first run
- OpenSL ES shim audio path for AndroidRT: `player/androidrt/src/openslessim.c` now plays — real `Enqueue`/`SetPlayState` streaming of S16 1/2-channel…
- Input shim for AndroidRT: NativeActivity games get a real `AInputQueue` instead of the silent no-op
- Android engine work: AndroidPak launches gained a memory pre-flight, and AndroidRT gained a host-testable probe for the GBM+EGL surface stack…
- Hardware decode investigation doc: docs/VIDEO_VPU_OFFLOAD.md records the desk pass over offloading the video player's decoder to the A133P's Cedar…
- Icon atlas for the shared rendered glyph set: every home card's icon tile, tool/emulator tile and launcher empty-state glyph used to be built from…
- "While you were playing": background work that finishes while a game, port or Wine app owns the screen — saved-track downloads, helper-tool and…
- Config-driven home cards: every menu card on the home screen (Continue, Media, Files, Packages, Apps, Favorites, Browser, Chat, Tools, Emulator…
- Embedded YouTube videos in the reader show the video's real thumbnail on its play card: the embed's video id maps to a `mqdefault.jpg` URL on the…
- Per-video playback quality: the video settings sheet's new Quality row (cycling Auto → 360p → 480p → 720p → 1080p) pins a yt-dlp format ceiling to…
- AndroidPak
- `Makefile` as the single entry point for the developer loop: `make dev`, `build`, `run`, `test`, `test-web`, `e2e`, `vet`, `fmt`, `lint`, `bench`…
- Issue forms for bug reports and feature requests, with the version, device and redacted diagnostics report asked for in the form, plus contact links…
- Pull request template that records the definition of done and separates a quick win from a change that needs a migration
- `.editorconfig` and an optional `.pre-commit-config.yaml` (gofmt, `go vet`, `node --check` on the builder scripts) so formatting noise stops reaching…
- The game power profile now lifts the CPU frequency ceiling, not just the governor: the TrimUI Smart Pro advertises a 2 GHz top OPP while some…
- The browser's toolbar reports how many ad and tracker requests a page load skipped, and a Filter chip turns filtering off for one site when a page…
- Audio
- Per-game launch options in the Games Library
- Backing out of a video no longer stops it
- The now-playing title in the top bar is a button: a click or tap, or A with the controller on the chip, opens what it names — the audio player for a…
- A random game picker in the Games Library
- Browser pages in the reader no longer lose their videos: a resolvable `<video>` element or video-bearing embed (YouTube, Vimeo, Dailymotion, Twitch,
- Scene-scoped background work: leaving a screen now cancels what it started
- `Ctrl+L` opens the log viewer from any scene
- Log exports no longer destroy the previous file: an export moves `logs.txt` to `logs.txt.1` and writes the new one atomically, so exporting after a…
- 720p frame budgets for the home screen: `go test -run '^$' -bench BenchmarkHome` reports a warm frame, a cold-text frame (theme switch) and one D-pad…
- Shorts feed cells and search-result cards in the Media browser now fall back to real artwork when yt-dlp ships none: a YouTube entry without a…
- Tools → Toolbox: install popular command-line tools on demand, and run them from the app
- Tools → Security & trust

- CJK text wraps without breaking kinsoku rules (I18N-CJK-1): `wrapWordsMeasured` /
  `preferTokenCut` in `player/notiftext.go` now keep a CJK run breaking between
  characters while never starting a line with 、。」 and never ending one with 「;
  `cjkBreakLegal` guards both the separator cuts and the default cut. Tests in
  `player/notiftext_test.go` (`TestWrapWordsMeasuredCJK`) cover the wrap case.
  Not checked: the ja/ko/zh-CN first-run tour catalogues and their translations,
  and CJK breaking in `wrapTextLines`/`core.go`.


- Ukrainian catalogue: `player/i18n/uk.json` now covers every key of the other catalogues (2,303 keys) and a new `player/i18n/uk.tour.json` covers the first-run tour (100 strings), so the catalogue test reports zero gaps for Ukrainian. Machine-translated pending native review.

### Removed

- The upgrade shims are gone (ARCH-7): an older config's Home layout is no longer moved to the current grid when it loads, its retired Vault button and cached Vault variables are no longer stripped, an old Settings section id (`datetime`, `keyboard`) no longer redirects to the section that took its rows, and `AppName` is no longer rewritten from "JukaHub 0.4.0". Backend: `player/home_migrate.go` deleted; `setSectionAlias` removed from the Settings catalogue, with `dateTimeOpenSettings` naming `general`; `removeRetiredVaultElements`, `retiredVaultVar` and `dropRetiredVaultVars` removed with `config_retired_vault_test.go`; the duplicate `AppName` check dropped from `finalizeConfig` and `Validate`. The Date & time and Keyboard fold into General and Controls stays, now as `setFoldedSections`. Not checked: a device carrying a config saved before this change.

### Changed

- The first YouTube extraction attempt now requires a format with sound too: a higher-ranked video-only MP4 can no longer leave a clip silent. The same requirement is asserted by a test for both site and YouTube selectors.
- A cut-off Windows emulator download now resumes from its `.part` with a Range request, keeps the part if the network dies again, and uses one part per release so a nightly tail cannot be appended to a stable archive. Range/Content-Range decisions are pure helpers with tests (DESK-12, partial).
- Windows builds carry a VERSIONINFO resource from `jukaconfig.json`; `packaging/windows/generate.py` renders the same resource plus an Inno Setup script and winget/Scoop manifests from the release's SHA-256, with `make test-packaging` checking the generator (DESK-4, partial).
- Juka's voice has its own volume setting, logs how much of the first word was waiting for Groq versus the device, and remembers a 400/404 missing speech model for the rest of the run instead of retrying it (SND-14, partial).
- Supply chain checks tightened: the weekly govulncheck now fails on reachable findings, a weekly CodeQL workflow covers the Go player and the builder's JavaScript, and the Windows build verifies the three SDL dev tarballs against the same SHA-256 pins CI uses (SEC-10).
- Windows builds declare per-monitor-v2 DPI awareness in an embedded manifest and keep SDL's DPI handling in step. A remembered desktop window now restores its size, position, monitor, maximized and borderless state on the next start, with clamping after a monitor is unplugged or resized; Display gains borderless and monitor rows, and F11 keeps the windowed geometry. Verified with a full `build.bat` build; the visual DPI checks are logged as pending in the hardware validation log (DESK-2, DESK-3).
- The arm64 helper build root is pinned to the dated Ubuntu focal snapshot `20250530T000000Z` with hash-checked pip wheels, and the helpers build their own supported OpenSSL 3.5.9 and miniupnpc statically. chiaki-ng configures fully disconnected, BUILDINFO names the root and each pinned source, and Box64's v0.4.4 tarball digest from the AUR was checked once against the pinned commit (TEST-15..18).
- Bluetooth left off stays off after a sleep or wake. The stored choice is re-read after every resume and on a slow watchdog instead of only in a short start-up window, an explicit Off clears the "on this session" latch, and internal scans no longer remember themselves as an On or write a next-boot On intent. Airplane-mode restore also respects the stored Off.
- A typed short-video site's Play now prefers a stream that carries both picture and sound; the old format ranking could pick a video-only MP4 and leave the clip silent. The whole-file fallback asks for a muxed file too, keeping the joined-stream fallback for sites that have none.
- No built-in text names a particular short-video host: the site screen and docs speak generically, and only a domain you typed appears on its own tile or in a search message.
- Less work on a frame: thumbnail crop sizes are cached with the decoded texture instead of queried through SDL for every card, the browser memoizes containing-block rectangles and closes paint runs with a string builder, the media hub reuses the network state sampled by its tick, and the video overlay reads the frame texture and its size under one lock. Playtime pruning filters its log in place rather than allocating a second 5000-record slice on every append (`BenchmarkPlaytimeSessionNote`: ~391 µs/525 KB → ~53 µs/360 B); smart-folder grouping no longer copies year/player strings or lowercases each genre twice (~980 µs/6224 allocs → ~765 µs/5724 allocs).
- The idle screen and Auto sleep wait out a loading screen: a video being resolved before playback starts, the modal loading card, a scene transition and a video-site search all keep the panel awake. The idle countdown restarts when the wait ends instead of dropping straight onto the screensaver. A browser page still on the wire counts as loading too, which is most of a heavy site's wait: the reader draws the page before its scripts, sheets and pictures arrive, so cnn.com on the handheld's Wi-Fi had no card holding the panel and the screensaver appeared over the page the user was waiting on (`browserPageLoading`, `player/browser_progress.go`, wired into `loadingScreenVisible` and the dock's `ambientAutoTick`).
- Video links on sites other than YouTube start faster: one neutral yt-dlp call instead of three YouTube player-client attempts, the first few site results warmed in the background, and downloads try the muxed file first. Site searches reuse their token and fetch posters in parallel.
- The game audio plugin's RetroArch and LADSPA interfaces are checked field by field against the upstream headers, and the DSP API version 1 choice is recorded (SND-9)
- Media player: smoother, with controls that step aside
- Leaving a screen stops its downloads
- Archives are unpacked through a rooted folder
- A shorter engineering backlog
- Dates in Mail, the calendar, the Ports store and Steam follow the language, the date order and the 12-hour clock
- The AndroidRT package is reproducible, and its loader must give the exact answer the handheld expects
- The release workflows upload what they built before any advisory step
- The low-battery guard acts once per low-battery episode, not once per JukaHub start
- Cinematic boot: the ground breaks like stone
- The browser removes ads from pages, not just their requests, and the page closes up where they were
- The browser floats figures, infoboxes and columns, and wraps text round them line by line
- The browser's layering engine stacks heroes, badges and sticky headers like a browser
- The browser lays out buttons, badges and inline boxes as the CSS says, and resolves the cascade like a browser
- The browser draws the page's colours and puts its items where the page does
- The browser uses the whole screen and pins fixed bars and sticky headers
- The browser's layering engine
- The browser's layout engine, further
- The browser draws older and simpler pages like a desktop browser, and more modern CSS right
- Cinematic boot: the logo falls from the screen to the ground
- No more buttons the handheld does not have
- Hints name the keys in your hands on every screen
- Last boot says "Kernel to Home" on the stock firmware
- Calculator: a real scientific calculator
- JukaHub's own PPSSPP build is PPSSPP 1.20.3, with no X11
- Downloads panel avoids repeated queue sorting
- More RAM returns when picture-heavy screens close
- Browser releases page memory when closed
- Pointers hide after 10 seconds unused
- The dead-code scan now runs with `make check`
- Quick start in Help now guides players through JukaHub
- The Patch package menu only lists real choices
- The Browser is JukaHub's built-in browser again, on every device — no WPE
- Cheats work for NextUI games too
- Boot as fast as possible: no boot animation and no stock menu by default
- "Which emulator?" asks whenever a game has more than one
- Audit toolkit installs what its tools need on the handheld
- Logs hide the exact secrets kept in JukaHub's settings
- Dates, numbers and sizes follow your language and clock
- Confirmations open on the safe answer
- Radio switches refresh the network status at once
- Automatic box art reuses the library's scan
- Dead code behind the test seams removed
- The chime reference plays the boot styles' knocks
- FTP keeps every folder that holds programs read-only
- Save-state pictures for every library game
- Test-only functions marked
- Tabs Home layout
- PS Remote Play: Play no longer freezes the panel
- Core updates on a full CrossMix card
- Runtime updates show their progress
- Game Profiles start games in the background
- Smoother moving backgrounds
- Tabs Home action tiles
- Maintainer checks
- Screenshots show where they were saved and stay in JukaHub's folder
- Cover art matching is much less strict
- Faster offline voice on the TrimUI handhelds
- JukaOS v2 defaults: the Tabs Home and the Cinematic boot
- Juka's offline voice answers faster
- Chat uses the device name when Your name is empty
- The Games library fills the screen, with a button for every console
- RetroArch is searched for, not just looked up
- The release no longer waits for the offline AI build
- Offline voice commands are faster
- Juka's offline voice no longer goes quiet between sentences
- Offline speech answers right after you stop talking
- Offline answers start in seconds
- JukaHub's own PPSSPP for TrimUI is built automatically
- Offline speech is no longer inside JukaHub-Trimui.zip
- The liquid background is off by default
- HTML5 games run at full speed on the handheld
- The SDL DLLs are no longer kept in git
- Juka answers out loud sooner
- Microphone stick lights stay on and move smoothly
- The Smart Pro's offline voice downloads by itself and is the default without a Groq key
- Box art, emulator updates and PPSSPP on start
- Sharper, ring-shaped ripples on the Smart Pro
- Ripples spill the way the focus went, and overlays bounce
- The liquid background moves like water, not stamped circles
- The liquid background is on, and moving around stirs it
- The liquid background is easy to see
- The liquid background is calm and smooth
- A small Home bounce
- Phone Companion shows only the IP address
- The VPN's "Send one from your phone" opens the VPN card
- Alarm editor rebuilt for the pad
- Bluetooth's state comes from the kernel, not from `bluetoothctl show`
- Quick Settings switches Bluetooth on through the same bring-up
- The liquid background moves smoothly
- Back online faster after the handheld sleeps
- Starting with the device is one hand-over
- A time zone picked in Settings reaches games without a restart
- The config watcher sleeps while the Live Builder is unpaired
- Wine's Windows folder lives where symbolic links work
- DXVK only where it can run
- A Windows program starts in the background
- Android games draw through the firmware's SDL2 on stock TrimUI
- Big Android games stay on the card
- The Emulator updates setting says what it covers
- The weekly checks run AndroidRT's host smoke suite (TEST-4)
- CI checks less on every push, and the test suite is back to its core
- Remote Cast is now Screen Share
- Trophies are one press from Home
- In a Remote Play stream, Select is the touchpad and the PS button fires when Menu is let go
- The startup splash became the boot's quick hello
- DuckDuckGo Lite is the default search engine and home page
- A panic no longer exits as a normal quit
- Core updates ask before they install
- A failed Android game's toast names the Java piece it was missing
- AndroidRT builds without a single compiler warning
- Dates follow one format
- The controls guide lists the keyboard keys screen by screen
- A damaged config no longer stops JukaHub when its backup is good
- macOS and Windows metadata no longer appear as games, albums or files
- Scene-change toasts name the screen, not its internal ID
- The remaining package-level regexps compile on first use
- Synthetic input events are safe on every path
- Contributor guide has a first-task path
- The video player has new controls
- The Home pairing QR code is bigger
- One log, with real levels
- Home puts games first and reads at arm's length
- Faster start on the handheld
- A lean test suite
- About 5,300 lines of dead code removed
- One engineering backlog
- The builder forgets Font Awesome
- A new logo, in the glass design
- The goodbye scene's leftovers are gone
- Startup and shutdown are one glass card each
- Button sounds are a soft thump
- The legacy log is silent unless asked for
- Every screen now wears Home's design
- Focus, pills and highlights use the theme's accent
- The dark palette's surfaces are Home's blue-grey
- Lighter frames on the handheld
- The release offer is a quiet system chip, not a warning banner
- The Benchmark screen has one Run button that measures both phases
- The notification bell is a header button, not a headline
- Background polling stops while JukaHub is not on screen
- The handheld keeps its emulator cores current by itself, and stops piling up the builds it replaces
- A home frame no longer pays for work it covers up, and the focus lift no longer mints half a megabyte of texture per step
- The scene-navigation memory harness measures the box-art ceiling that actually ships
- One top bar on every screen, and a Back button you can find at arm's length
- Text is measured once instead of on every frame, which is what the handheld was spending its frame on
- The Browser's saved-cookie count now says which sites it belongs to
- The Package Manager's rows are half their old height
- The Wi-Fi picker's connected row now reads the same signal chain as the corner meter
- The classic Tools menu (the config's `Misc` scene) is a launcher page instead of a wall of wide buttons: a titled header with the Wi-Fi address…
- The disk pie chart only refreshes while its screen is up
- Element `width`/`height` values with surrounding whitespace are accepted, so a padded number from the XML dialect behaves like the same number in…
- The shell now prefers the device's GLES2 GPU renderer on handheld targets (the A133P's PowerVR GE8300 where the vendor stack provides it) and logs…
- Rounded cards, rings and circles are drawn from a cached render-target texture instead of repeating every scanline fill every frame…
- B — on the video player no longer stops playback: it closes the settings sheet, then leaves full screen, then floats the video into the mini window…
- [CONTRIBUTING.md](CONTRIBUTING.md) points setup and the pre-pull-request checks at the make targets, and keeps the raw commands for anyone without…
- The Emulators page states availability instead of hinting at it: each emulator tile carries an Available / Unavailable / Not installed pill at its…
- The launcher app grid is now row-virtualized: each frame visits only the rows the panel can show (plus one slack row for the partially visible row…
- Thumbnail decode budget: a freshly scrolled grid used to start a JPEG decode and texture upload for every visible row in the same presented frame…
- The Tools panel reads like the rest of the shell: its header opens with the same tools glyph as the Home tile, and each section heading ("FTP & IP"…
- The browser's D-pad model is reachable on real gamepads and follows the page: L3 (left stick click) cycles scroll ⇄ link mode alongside Tab, the…
- Power tools reads as a list instead of a stack of labels

### Fixed

- The arm64 build root now bootstraps from the **ubuntu-ports** mirror: snapshot.ubuntu.com only archives the main tree and has no `binary-arm64/Packages`, so every dated attempt failed after reading Release. Debootstrap is retried with a cached package directory and a wall-clock cap, so a slow or failed index cannot stall the job. Focal's public ports pockets froze in 2025-05, and `MIRROR` remains an explicit override.

- A launch script that names a core which is not installed now offers to install **that exact core** from the buildbot when it is published for the handheld, instead of only a "Get cores" shortlist that never contained it (e.g. `tgbdual` for Game Boy). Installing keeps the index CRC, load check and rollback the normal core installer uses. Pressing "Play anyway" through a certain, blocking finding no longer silences the card after two tries, so a doomed launcher keeps being reported instead of exiting quietly with code 1. Tests cover the exact-core decision and the fix button.

- Non-ASCII ZIP entry names no longer stop RetroArch from opening a ROM: such archives are extracted once to a temporary folder with flat ASCII names and the extracted file is handed to the launch script, while archives with ASCII entries keep their original path. Extraction is bounded (entry and total size, bounded copy), refuses traversal/device entries and cleans up on every launch failure as well as on game exit. The launch path now uses one helper with logged errors, so `.7z` no longer claims an extraction it cannot do and the temporary folder cannot be left behind.

- A 32-bit ARM port is no longer refused on a firmware that runs 32-bit ARM programs. JukaHub judged a port's `port.json` arch list against what JukaHub itself was compiled for, so every `armhf`-only port was "it cannot run here: armhf only" — on the stock TrimUI firmware, whose own apps and `/usr/trimui/lib` are 32-bit and whose PortMaster probe declares `DEVICE_HAS_ARMHF="Y"`, the Ports Store then installed Chip n Dale and the launch refused the port it had just installed (JH-BX7RA2). The verdict now asks the firmware: the same 32-bit loader probe the spatial-audio path already uses (`spatialArm32Possible`), and an armhf-only build it finds a loader for becomes a new `32-bit build` state that launches instead of explaining, with the Ports Store and its `why not` answering the same question before a download. An x86-only build, and an armhf one on a 64-bit-only CFW, stay refused; a mixed armhf/x86 list stays refused rather than vouching for a build that cannot run (`portCompatOnHost`, `portArchFitsThisHost`, `portArchRunsARM32` in `port_compat.go`). Tested for both firmwares, the x86 and mixed lists, the store's two answers, and the badge and note. The same report listed `Emulator: portmaster:port-script — MISSING` for a launch JukaHub had refused: the library's stand-in launcher name (a Ports, Android or HTML5 row has no emulator path) was read from the card as a file. The report now names no launcher, and no absence, for a stand-in (`launchReportLauncherFile`, `launchreport.go`); `TestLaunchReportSkipsStandInLaunchers` pins it. No handheld was here to start the port.

- A core is no longer blamed (and rolled back) for a game RetroArch could not unpack. The core bsnes needs the game uncompressed, so RetroArch extracted the zip itself and failed: `[ERROR] [Content]: 無法從壓縮檔中提取檔案: "…/[日]魔法騎士雷亞斯.zip#J ħ… .sfc"` — the member's name is not UTF-8, which is what a zip written by a Windows set to a Chinese code page holds, so nothing ever reached the core. JukaHub read the exit status alone, called the core build it had installed on probation a failure, put the healthy build before it back and told the player a core JukaHub had just installed could not start the game (JH-2NGU95). That log line is now its own certain finding — the archive, its folder and the member's encoding, with "the core build is not at fault", and because it is not a core finding the probation and the rollback no longer happen (`gameDiagArchiveMemberRe` and the unpack case in `gameDiagLogFindings`, `gamediag.go`; `gamediag_archive_test.go` holds the report's own lines and asserts the launch is left unclear). The card's advice — unzip on a PC and start the game file — was not tried on a device here.

- "A library it needs is not on this handheld" now looks for the library before it says where it is not. The card answered `libpng16.so.16` with "Neither the port's own libs folder nor the firmware has it" without opening either, so a copy that was present but could not be loaded got the same answer, and a reinstall was advised for a cause that may not have been that (JH-PFWRRR: Cave Story-evo). The finding searches the port's `libs`, `lib` and own folder and the firmware's library folders, names the folder a copy was found in — "it is there, but the program could not load it", with the wrong-processor and cut-short-copy reasons — and only says the folders do not have it when none of them does (`gameDiagPortLibPlaces`, `gameDiagPortLibSearchDirs` in `gamediag_port.go`; `TestPortLibFindingLooksForTheLibrary` covers both answers). Not checked against a real port folder on the card.

- TrimUI Smart Pro S (TG5050) is identified from the stock firmware's own `/etc/model` board id before a shared launcher binary or the 1280×720 panel both Smart Pros have, so S-only behaviour (fan, Home key, DRM, driver layer) no longer falls back to TG5040 when the A523 chip read is incomplete. The release manifest's firmware floor is now per board — TG5050 uses 1.0.1, the A133P models keep 1.0.4 — instead of one universal value that excluded real Smart Pro S firmware. Background tool installs no longer restart on every Wi-Fi probe flap (two quiet retries per run, five minutes apart) and their failure toasts no longer beep or pulse the motor, which was the repeated buzz/shake and the busy spinner that kept the handheld warm. Tests pin the reconnect guard and the board-id precedence. JukaHub never reads `MinFwVersion.txt`; that file belongs to other installers. A real TG5050 was not available for validation.

- The idle screens name the button that presses each of their chips on every handheld, the Brick included: the dock's bottom row dropped its button badges (A / L1 / R1 / Y / X / B) as soon as the row did not fit the panel, and the Brick's 1024×768 4:3 screen is narrower than the Smart Pro's, so its owner had six buttons and nothing saying which button pressed one. The button people reach for is **B** to leave, and with the prompt gone the screen read as stuck. The badges are now the last thing the row gives up instead of the first — badges with every label, then the badges with only Play's label, then the labels alone (`ambientDrawButtons` in `player/ambient.go`) — and each badge is drawn through `hintKeyFor`, so it names a keyboard's key (**Enter**, **Esc**) when that is what is in the user's hands and follows an Accessibility remap like every other hint. The starfield stops telling a handheld owner to press a key it does not have: its hint reads **Press any button to wake** (and its receipt **Backdrop cleared · any button wakes**), in the keyboard's words on a desktop or with a keyboard attached (`saverWakeWord` in `player/screensaver.go`, the rule `inputhints.go` already applies). A press that wakes a darkened panel or the starfield is still spent waking it, so the press that leaves is the second one; the badge is what makes that readable. Not checked: a real Brick's panel.

- JukaLand and the hub's other real-time apps are smooth again, and faster than before: JukaLand, Solitaire, CHIP8, Pads and Synth were drawn on the menus' cadence — 30 fps, idling to 24 and then 15 fps as soon as a thumb stopped — and, since Automatic CPU speed arrived, on a menu's clock (a 1.2 GHz start and an 816 MHz floor) because nothing told it those scenes are not menus. JukaLand's world therefore moved at a quarter of the screen's rate while its frames waited on the CPU; nothing on screen had got slower, which is why the drop was hard to place. The main loop now gives them the same 60 fps frame budget an HTML5 game gets (`html5FramePace`), and Automatic CPU speed classes them heavy like the Synth and HTML5 games: the session starts at the top of its table, never goes below 1.2 GHz, and the settings row names the app. Backend: `player/realtimeapps.go` (`realtimeAppName`/`realtimeAppActive`, by scene name), the frame-pace condition in `main.go`, and the new case in `autoPerfHubContext` (`player/autoperf.go`); `realtimeapps_test.go` pins the five scenes, that menus are left alone, and that the class is heavy (menus stay menus, Synth and Pads keep their own names). Not checked: a frame rate measured on a Smart Pro.

- JukaHub installs an update nobody answered for a day, so a handheld that never opens Patch no longer stays on an old build: the offer is one toast a launch plus the header's **Update** pill, and nothing installed it by itself. Each release's first offer is now stamped (`AvailableUpdateSeenAt` in `player/patch_engine.go`, kept across re-checks by `markUpdateAvailable`), and after 24 hours the cached release is scheduled the way **When charging** installs it — on the charger, after fifteen minutes untouched, never over a game, still refused below 30% battery — with a toast and a notification saying why (`upchDayOut`/`upchDayOutPlanFor` in `player/upch.go`, called at start and after every check in `player/autoupdate.go`). A release still downloading is nudged, not installed; one the user skipped in Version history is never scheduled; without a network or card space the offer simply waits. Backend: `upch_dayout_test.go` pins the day boundary, a backwards clock, the skip, an existing schedule, the cache requirement, and that a re-check keeps the first stamp while a new release starts its own. Not checked: an install after a day on a handheld.

- A GameCube or Wii game that crashes in Dolphin no longer crashes the same way every time: the three speed trades Dolphin's own documentation warns can crash a game — the console CPU's reads of the GPU's picture skipped (`dolphin_efb_access_enable`, Fastest), the frame-buffer copies deferred (`dolphin_defer_efb_copies`, every level) and the emulated CPU at half its clock (`dolphin_cpu_clock_rate`, Fastest, which is Automatic on the Smart Pro and Brick) — are handed back at Dolphin's own values for the game that crashed, in its own options file (`config/dolphin-emu/<game>.opt`), with the rest of the level kept so it stays as fast as it can be. Every GameCube speed level leaves a game's own options alone (existing rule), so the fix sticks for that game only; a second crash with the file in place says the trades were not the cause and points at the game file, the build and the GPU driver instead. A RetroArch that keeps one options file for every game (`global_core_options`) is told the two options to set rather than changed behind the player's back. Only SIGABRT/SIGBUS/SIGSEGV count — not SIGILL (a build for another CPU, already its own finding), not an out-of-memory SIGKILL, and not a crash while JukaHub held the screen for its in-game menu. Backend: `player/dolphin_crash.go`, wired into `gamediag.go`'s exit path beside the video-driver fallback; `dolphin_crash_test.go` pins the restored table, the EFB/clock detection, the per-game path, the global-options refusal and an idempotent write. Not checked: a GameCube crash on a handheld.

- A GameCube game in a Dolphin core from before 2026-10-23's dual-core fix no longer freezes about ten seconds in and costs the handheld a hard restart: every GameCube speed level forced `dolphin_main_cpu_thread` on (the setting that matters most on four slow cores), including in a core build JukaHub could not replace because the download failed or the handheld was offline. Such a build now runs the emulated CPU on one thread, so it plays instead of freezing. Every level JukaHub writes turns Dolphin's dual-core mode — its CPU on a thread of its own beside the GPU's, both cores the chip can give it — on whatever the options file holds, and nothing pins a game to one thread for good any more: the crash fallback keeps dual core in the game's own options file (`dolphinCrashTable`), so once a fixed core is in place that game is back on both cores, and the one thread an old build needs is written by the launch itself, for that launch only. A card RetroArch has written no core options file on yet (the first game after install) used to have nowhere for that one setting to go and froze anyway; JukaHub now makes the core's own options file (`config/dolphin-emu/dolphin-emu.opt`) for that launch and takes the key out again when RetroArch exits. **Dolphin's own** is left exactly as Dolphin ships it, dual core included (Dolphin's own default is on), and the log names an old build under that level rather than quietly taking a core away. Backend: `dolphinSpeedSingleCore`/`dolphinSpeedStaleCore`/`dolphinSpeedNewOptionsFile` in `player/dolphin_speed.go`, `dolphinCrashTable` in `player/dolphin_crash.go`; `dolphin_speed_test.go` pins that Fast and Fastest write dual core, that Dolphin's own writes nothing, the old build's one thread, and the file made (and not made) for a card without one. Not checked: a launch on a handheld with an old Dolphin core.

- A PS2 game that crashed on its own loading screen no longer loops through settings that cannot help it, and JukaHub stops creating two of the ways the core can die at a start. ARMSX2's `.info` is now the core's own file (JukaHub used to write a minimal one): it carries `hw_render = "true"` and `required_hw_api = "Vulkan >= 1.1"`, which is how RetroArch knows ARMSX2 draws through its Vulkan context rather than a picture of its own, plus `core_options`, `database` and the rest; a card set up by the previous version gets the file replaced on the next launch. RetroArch's automatic save-state is off for PS2 starts: an ARMSX2 state is a PCSX2 snapshot tied to the core build, the GS renderer and the settings it was made with, and auto-loading one after an update or a renderer change ends the core before the game draws — memory-card saves and the in-game menu's slots stay. A crash in the start's first half minute with **PS2 speed** on Fastest (JukaHub's EE at 75% with mild cycle skipping, the trades PCSX2's own documentation warns about) is retried once per game and core build with ARMSX2's own timing — EE at 100%, no cycle skipping, the BIOS intro — before the renderer is suspected, and a crash with no renderer failure in RetroArch's log now says the game or the ARMSX2 build is what failed rather than switching to Software/OpenGL. Automatic also stops switching to them at all on a RetroArch that has Vulkan: ARMSX2 requires Vulkan, and neither ever created a render device on this firmware (both stay in **PS2 renderer** as a manual choice). Backend: `ps2CoreInfoText`/`ps2EnsureCoreInfo` and the record's `accurateGame`/`accurateTried` (`player/ps2_setup.go`), `ps2RendererChain`/`ps2AccuratePrepare`/`ps2AfterGame` (`player/ps2_video.go`), the skip in `emuSpeedPrepare` (`player/emuspeed.go`), and the PS2 arm of `prepareSavestateResume` (`player/savestate_resume.go`); `coreinfo_test.go` and `savestate_resume_test.go` pin the `.info` upgrade and the PS2 switches. Not checked: a launch on the handheld.

- A PS2 game no longer takes RetroArch down when Select + L2 opens the in-game menu (JH-ZCUCJG, JH-4GTJER): JukaHub installed ARMSX2's core without the `armsx2_libretro.info` beside it, and RetroArch 1.20's GET_STATUS answer — the command interface the menu's own pause uses — copies the running core's system id without checking it, so the missing id ended RetroArch on SIGSEGV at 0x0 the moment the menu asked. JukaHub now writes (and repairs) the core's `.info` with `systemid = "playstation2"` when it installs the core and before every PS2 launch, and a core whose `.info` names no system is given no commands at all instead of a status question. The card also stops blaming ARMSX2's renderer for a crash in the seconds after JukaHub grabs the pad (it used to switch the GS Renderer to Software, which draws a black screen on this device) and never quotes a log line that was not in the log; ARMSX2's own build is no longer described as a buildbot build that "links no GPU library". Backend: `coreinfo.go`, `ps2EnsureCoreInfo` in `player/ps2_setup.go`, the port guard in `prepareGameMenuStates`, the take timestamp in `gameassist.go`/`ps2_video.go`, and `coreOriginOf`/`coreReplacedIssue`; `coreinfo_test.go` pins the writer and the core-file check. Not checked: a launch on the handheld.

- The app checks for its own updates at every launch again, and keeps checking while it stays open: the startup check used to be skipped when the last check was less than 30 minutes old, so a release published between two launches was only found by **Tools → Patch → Check for updates** (and a handheld started before its Wi-Fi associated heard nothing for the whole session). The launch now runs its own check unless one happened in the last five minutes (a crash-restart loop), retries sooner when the boot's core pass or a tool install holds the Patch lock or when GitHub cannot be reached, and repeats every 30 minutes after a check that answered. Backend: `autoUpdateLaunchDue` / `autoUpdateNextWait` and the checker loop in `player/autoupdate.go`; `autoupdate_test.go` pins the launch stamp handling and the retry pace. Not checked: a device start with Wi-Fi coming up late.

- The JukaHub update shows its real download: the install bar used to read "Received 0 B" with an indeterminate shimmer for the whole archive because the app-update download reported no bytes, so the percentage, the size and the time left were never shown. It now drives the same progress path every other download uses. Backend: `downloadToFileProgress` with `installBarProgress` in `StageJukaHubUpdate` (`player/autoupdate.go`). Not checked: an update downloaded on a handheld.

- OldBits Hub starts on the Smart Pro again: its launcher was moved onto JukaHub's direct bash path with the other bash-dependent ports, which stopped it from starting there, so it keeps the firmware's Ports launcher (the same one MainUI uses) unless **Try it directly** was chosen for it. Backend: the `oldBitsHubScriptName` exemption in `portBuildLaunchPlan` (`player/ports_env.go`), with the launch note recorded in the port's log. Not checked: a launch on a Smart Pro.

- A game started on JukaHub's glibc gets its own `/dev/shm` when the firmware has none (JH-HW3M9G): the buildbot's SwanStation build of 2026-11-28 keeps its memory arena in a POSIX shared mapping, CrossMix on the Smart Pro S mounts no `/dev/shm`, so `shm_open` returned `ENOENT` and the game stopped after 1.1 s with `[Create] shm_open failed: 2` and `Failed to allocate memory` — which the card read as a bad core build and rolled back. The launch's setup script now creates the folder and mounts a mode-1777 tmpfs over it inside the game's own mount namespace, keeps a `/dev/shm` the firmware does have as it is, and says so on the launch's stderr when neither works; nothing outside the game sees a change. Backend: `raGlibcSetupText` in `player/ra_glibc.go` (the firmware's `mkdir` beside `mount` and `readlink`); `ra_glibc_test.go` pins the step and that it sits after the namespace check. Not checked: a launch on a handheld with no `/dev/shm` (the fix is reasoned from the report's RetroArch log; no device run), and the shell script was only syntax-checked, not run.

- The Live Builder's pairing proof was always an empty signature: WebCrypto returns `ArrayBuffer`s and the byte-to-hex helper treated them as empty arrays. It now wraps them as `Uint8Array`, and the web tests check the signature/nonce headers instead of the old plain code header.
- Configs written with the pre-normalisation built-in salt decrypt again: `decryptData` retries the original derivation when the current key fails, without guessing at user-supplied key material.
- `TestPkgPublishApps` no longer asserts a Unix executable bit on Windows, where NTFS cannot store one.
- The shared SDL installer finds `curl.exe`/`wget` when `curl` is not on a Git Bash PATH, and the TrimUI build test skips on host toolchains that emit no `GLIBC_*` symbol versions instead of calling a good binary bad; both still fail on CI.
- The repo's own `make check` is green again: gofmt, vet, the Go and web suites, workflow/link/backlog checks and the test-only seam comments all pass.

- A Windows launch that stopped because a library this firmware has is too old says so on its card and in its report: JukaHub reads Weston's own `Failed to load module: …: undefined symbol: X, version V` line from the session's log and names the function, the library that should answer it and the version — `libz.so.1 is too old: no inflateValidate (ZLIB_1.2.9)`, which `libpng16.so.16` needs — instead of only "Weston stopped while it was starting", and the same three are the report's first finding (JH-6G5TZF, JH-2S4CSH; `wine_weston_cause.go`)
- Notepad++ and Wine Test start on a stock Smart Pro again: WestonPack's libpng16 asks zlib for `inflateValidate`, the one function zlib 1.2.9 added, and the firmware loads zlib 1.2.8, so Weston stopped at `undefined symbol: inflateValidate, version ZLIB_1.2.9` in every mode. JukaHub gives the session a shim that answers that call and keeps the firmware's own zlib underneath, so everything else is still its code (JH-6G5TZF, JH-2S4CSH)
- Minecraft's Java port starts on a stock Smart Pro: PortMaster's LÖVE runtime (the port's own launcher menu) loads libmpg123, libvorbis and libvorbisfile from the firmware, which has none of them, so JukaHub installs Ubuntu's ARM64 copies (pinned packages, SHA-256 checked) on the first port start with Wi-Fi on and puts them last on the port's library path (JH-TKWGE5)
- The launch card no longer says a runtime is missing when a port's own rename of PortMaster's `*.aarch64.squashfs` images fails with every runtime its `port.json` declares in place — Minecraft's launcher does that on every launch after the first
- OldBits Hub starts on stock firmware: a port under Roms/Ports that needs bash runs under JukaHub's, not the firmware Ports launcher's BusyBox sh
- A port's launch card names BusyBox's `export: illegal option -f` as the cause, and shows the line it printed instead of "JukaHub found nothing" when the log holds an error no known cause matches
- Browser: an ad cut out of a page takes the box it was the whole of, so its slot no longer draws as a blank gap
- Notepad++ and Wine Test start again: Weston's own modules are given the one library the WestonPack image leaves to the firmware
- A port is given no shell option set from JukaHub, and a script that stopped on an unset variable is named on its launch card
- A port that crashed is no longer blamed on memory when PortMaster's own cleanup stops its key mapper
- A port that needs PortMaster's files installs them instead of failing
- A port whose own game files are missing says so, and the launch card stops blaming PortMaster or a probe command
- Smart Pro launches for GameCube, PSP, Xbox and Windows apps
- PlayStation 2 on every TrimUI model: a folder, a tile, and a start that draws
- Media player: frames on time, seeks without jumps, volume kept
- Browser: a page's video plays in its place and opens in the player; long pages load all their pictures
- Music: internet radio stops, and the player's media controls take the pad
- Browser: tapping a video plays it; script players get a play card; storage stubs; nested layers at their own foot
- Player: caption size works, captions readable without a panel, films start in your languages; the Browser plays `<audio>`
- Windows apps: Wine gets as far as the program, and a display that never comes up no longer freezes the handheld
- Download links download; nested positioned boxes; cleaner, faster pages
- Heavy pages such as cnn.com open, and open sooner
- GreenOvercast's launch card names the real cause, and JukaHub works round a saved sign-in GreenOvercast cannot read
- PPSSPP opens from its Emulators tile, and the launch card no longer blames setterm
- Windows apps now reach Wine through WestonPack on the Smart Pro
- Animated content shows, drop caps and small caps draw
- List markers follow CSS, and newer CSS is read
- Lists in the Browser, as on Wikipedia's Main Page
- PSP games stopped at once after one bad PPSSPP run
- Submitting a launch report froze the screen for 7.5 s
- Bug reports' recent log was filled with frame-rate lines
- Tables in the Browser: cells with paragraphs, nested tables, unclosed markup
- Emulators page: an emulator that could not open said nothing, and some could not open at all
- Bug reports kept the oldest half of a long log
- Pages in other scripts draw their words, not "…"
- Off-canvas menus stay off the screen, and floated menus line up
- DuckDuckGo Lite's results read like a browser's again
- Search forms look like their page made them
- The first-run tour fits its card again
- JukaHub started from another folder works from its own
- The software dimmer covers the boot and the goodbye too
- Continuing a game from another device no longer copies saves beside a running sync
- A power cut while an update is being undone no longer leaves half of each version
- GameCube on TrimUI: the buildbot's Dolphin gets the last library it lacked
- Xbox games on a Brick Pro: hakuX gets the build for its screen before the game starts
- No games started: RetroArch is installed when the games' one is gone
- Windows apps: Notepad++ starts on a stock Smart Pro
- Stick lights: no flicker every two seconds
- Bluetooth stays off after a restart
- Brightness and volume come back after a restart
- Browser: padded cards and panels are as wide as their box again
- Browser: centred and justified lines of an indented paragraph stay inside it
- Browser: no debugging line on every page layout
- Browser: a table's last row keeps its bottom padding on the page
- Browser: a table row holding one spanning cell no longer paints over the row above it, so a trailing or row-wide `colspan` reads as every column it…
- RetroArch could not be installed on a Smart Pro whose card had none
- Browser: a painted or indented block no longer takes its top inset twice
- "RetroArch cores folder not found" on cards without a cores folder
- JukaHub's threads no longer stay in the idle I/O class after a heavy-game boost
- A new game's launch settings are no longer undone halfway through its preparation
- PSP games no longer play to a black screen on the A133P handhelds
- Emulator downloads on a Smart Pro no longer all stop at "needs GLIBCXX_3.4.30"
- A Bluetooth headset gets its sound back when BlueALSA stops answering
- JukaHub builds, and so releases, again
- The menus get every core back after a game
- Dolphin no longer stops at "libusb-1.0.so.0" on TrimUI handhelds
- Dolphin installs on a Brick Pro when JukaHub's own build is not there
- JukaHub's own Dolphin build can no longer pick up libudev in CI
- Chat no longer freezes for seconds on a photo
- Xbox games no longer stick on JukaHub's screen, and Menu opens hakuX
- GameCube and Wii have their folders now
- Pulling a Go dependency update no longer stops the build
- "Can't update the hub, it failed during update"
- Dolphin "cannot load on this firmware", and cores that cannot work on a TrimUI handheld
- Voice tab: "This voice server does not let guests open rooms here"
- A game and another screen taking turns after a sleep
- The exit status after a stop
- Tetris froze, 2048 stopped adding tiles
- PortMaster stuck on its splash
- PortMaster on a stock Brick or Smart Pro, again
- A bug report says what PortMaster did
- Sending a bug report no longer freezes the screen
- Next no longer drops a song from the play-next queue
- A port that stops at once now says why
- An offline AI question can now clear the full set of caches immediately after an automatic light trim, instead of waiting for the trim's 15-second…
- Video speed really changes the speed
- Music and audiobooks keep their place at another speed
- Aircrack-ng and Nikto install and run on the handheld
- Juka's vision cache now has an 8 MB handheld / 12 MB desktop byte limit for processed pictures and video frames, and releases them under memory…
- Chat image downloads now use one pending slot instead of accumulating multiple 32 MB buffers; avatar downloads use four 1 MB slots
- Release builds embed current Help pages and filed reports show the update channel
- Cancelling Windows subtitle fetches stops the entire yt-dlp process tree
- Windows update helpers start safely from folders with `&` or parentheses
- New mail and calendar secrets join log redaction on the next frame
- Destructive choices on Tabs Home and Remote Play now open on Keep
- John the Ripper runs on the handheld instead of stopping at its config
- The X1 pill is green only while an Xbox is actually there
- Quick Settings' Wi-Fi and Airplane Mode switches work without a working `rfkill` program
- The in-game menu fits short screens
- Game Boy, Game Boy Color and GBA games start again when a core update broke mGBA
- JukaHub's icon in the TrimUI Apps menu is the size of the others
- PS4/PS5 Remote Play reconnects after the handheld sleeps
- The shader speed check measures something now
- Stick lights no longer blink
- N64 (and other GPU cores) no longer broken by the automatic core update
- Boost no longer resets a game's other core options
- PortMaster opens on a stock TrimUI Smart Pro
- The private glibc is Ubuntu's newest signed build, with bash and the C++ runtime
- Quick Settings ignored the mouse, and L2/R2 never reached it
- The Patch manager remembers installed packages, and Remove deletes them
- A restore writes only JukaHub's own data files
- Browser cookies: fewer writes to the card
- Scene Terminal commands stop after two minutes
- Radio and podcasts no longer go silent for good when the stream stops
- WebP pictures open on the stock Smart Pro
- Picture and video questions to Juka survive a sleep
- The surface probe measures the EGL a game run uses on the stock firmware
- A stream that stops sending no longer freezes the player
- Browser cookies keep their HttpOnly flag
- A crash no longer leaves a game running under the menu
- Xbox 360 library lists what Xenia opens
- Windows launchers keep their game on screen
- A backup can no longer replace JukaHub's own files
- Stock TrimUI HTTPS tools and system log
- Stock Smart Pro startup and time-lapse codecs
- PortMaster catalog screenshots
- Watch Party guests play YouTube rooms
- Wi-Fi sign-in pages and network changes
- Juka after a sleep
- The Downloads queue never picks AV1 on the handheld
- Time-lapse for Wine profiles
- Home search opens pages, not rows
- The Games tab's Install badge knows per-game emulators
- Command Deck and Juka tools
- Archive extraction trusts less
- Secrets stay out of every log
- PS5 pairing helper errors
- Remote Play helper check
- Wine profile timelapses
- Music: no lost last second, no silent race through the playlist in games
- Internet browser: pages load whole and styled
- Code-scanning alerts, November batch
- A smooth focus bounce on the Smart Pro
- JukaHub OS boots straight into JukaHub
- The interface no longer hangs
- Bluetooth headphones: a BlueALSA that is running but not on D-Bus is dealt with
- Battery "Cold" no longer tells you to stop charging
- jukauser.json is no longer rewritten when nothing changed, nor ten times a second from Accessibility rows
- Diagnostics' frame-time length read "31m8000000000s"
- Hey Juka stopped swapping microphones in a quiet room
- Diagnostics name where RetroArch was found
- Automatic box art no longer re-reads a console's cover list for every game it cannot get
- Diagnostics wrote "30m3000000000s" for a frame-time window
- Screen time is written to the card every two minutes instead of every 30 seconds
- PSP games: the pad works and Menu gets you out
- PSP games start again on the TrimUI Smart Pro
- RetroArch games and saves are found on the handheld
- Wi-Fi reconnects by itself on TrimUI
- CI no longer sits on "Build optional offline AI"
- Offline answers no longer stop at "3." in "3.14" or at "U.S.",
- Offline game hints start faster:
- Settings no longer offers an offline AI update that would download the same files again,
- Hey Juka no longer switches itself off for the session when the SD card is slow at startup,
- Offline game hints are read out to the end
- A stalled offline-voice download stops after a minute
- Restores and reloads keep current settings
- Box art reached only the first consoles; numbered PSP ISOs got none
- Bluetooth headphones on the Smart Pro got no sound
- PPSSPP did not update itself on the Smart Pro
- Asking "is Wi-Fi on?" turned Wi-Fi on
- CrossMix: RetroArch games start from JukaHub again
- TrimUI Brick Pro on CrossMix: games that did not start said nothing
- Saved videos and tracks finish again
- Stick rings blinking every two seconds
- Games with no exact box-art match got no picture
- Stick lights stayed dark on the TrimUI
- Settings → Stick lights is tidier
- Bluetooth pass (switch, pairing page, headphones, controllers)
- Offline voice: "voice settings download: checksum did not match"
- Video and sound stay together
- Background music that started by itself can be found and stopped
- A RetroArch game keeps its sound after the in-game menu (Brick report)
- YouTube streams again once JukaHub's own ffmpeg is installed (TrimUI)
- RetroArch is found wherever it is installed
- Bluetooth headphones get JukaHub's sound
- PS Remote Play Play button now streams from a renamed JukaHub folder
- APK Store appears in Packages on Windows
- One name for you everywhere
- The Continue card follows the theme
- Settings audit
- Bluetooth can start the XR829 on the TrimUI Smart Pro when the firmware left it off
- Box art is found for games again, automatically and from Fill gaps
- Bluetooth on the TrimUI Smart Pro: the chip is found and started
- Quick Settings no longer leaves Bluetooth unpowered behind an rfkill block
- A Bluetooth device that does not connect gets advice on the stock firmware
- Leaving JukaHub no longer leaves CrossMix glitchy
- A video that would not stream now really downloads, and shows it
- Saving YouTube videos uses yt-dlp's own clients
- Labels cannot print a protected setting
- Long About values stay inside their cards
- Remote Play uses the home address only when this console answers there
- PS Remote Play's console options cannot overwrite a pairing saved at the same moment
- The Phone Companion's PIN budget is per address
- A clock jump cannot replay a scheduled task's missed runs
- A cross-origin script's error no longer leaks its text or address
- An x86-64 PC no longer asks for Box64 to run its own Wine
- The Smart Pro no longer installs Hangover, which its firmware cannot load
- Runtime archives unpack on exFAT and FAT cards
- A WestonPack that resets every device is refused
- An empty or broken `Apps/AndroidRT` no longer hides the AndroidRT that ships with JukaHub
- xemu installs can no longer take the debug build
- A final release beats its release candidate
- hakuX housekeeping (XBX-6)
- Install failures say what went wrong
- Rolling back waits for a running update
- The Core builds page no longer says "Auto-update on" on a Linux desktop
- Starting JukaHub no longer hands out trophies
- What changed in a session survives the restart
- No `(s)` plurals and no `N/A` in the UI
- The progress track follows the theme
- A scrollbar thumb stays in its track
- The full-screen now-playing title centres on what it draws
- The Downloads list stays inside its panel
- Regexps compile on first use
- Attribute values serialize like a browser's
- The Remote Play helper build gets past chiaki-ng's libevent check, with a readable log
- A key that opens a text field no longer types its own letter on Live TV or Media
- "Use JukaHub on 90 days" meant 90 of the last 91
- An update that kept coming back after it was installed is fixed
- Thermal throttling is visible on the handheld
- Labels no longer expand protected settings
- Animated wallpapers release frames while a game owns the screen
- Focused game covers no longer decode during drawing
- UI font sizes share one in-memory source
- Voice finds the Smart Pro's microphone
- The power-on boot moves on the handheld
- WPE Browser gets the animated wallpaper's memory too
- A release offer that is gone no longer answers a tap
- Updated the game library and accessibility docs to match the app
- Launch failure help survives wrapped errors
- The Remote Play helper build gets past chiaki-ng's configure
- Remote Play looks for its helpers where an update puts them
- The Smart Pro has a microphone
- A wallpaper picked in the picker is kept
- Watching the screen no longer stutters the handheld
- YouTube subtitles say "no subtitles" much less often, and say why when they do
- Leaving JukaHub no longer puts two launchers on the TrimUI's screen
- PS Remote Play hands the screen over cleanly and brings you back to JukaHub
- RetroArch started from CrossMix's or the stock menu behaves as it did before JukaHub
- Games and emulators start with the firmware's environment, not JukaHub's
- Local play and per-game options no longer break RetroArch on stock and CrossMix launchers
- Core updates land where RetroArch loads them, and the first one comes soon
- No more phantom PPSSPP, mGBA and Flycast "updates" on the handheld
- The PS Remote Play panel no longer sends people to Link Device for the Account-ID, and PS4 pairing asks for it too
- PS Remote Play's native helpers finally ship
- Two stream-helper bugs that ended streams
- Remote Play's PIN fields open on the digits, and the helpers run without their execute bit
- The TrimUI firmware keeps hearing its settings file
- Files' action sheet: a held key no longer confirms what it armed
- "Start JukaHub at login" now really boots a TrimUI into JukaHub
- A tag with a stray quote no longer freezes a page load
- Pages no longer draw blank because of attribute or pseudo selectors
- The `hidden` attribute hides
- Long notifications are shown whole
- A picture attached in Chat left Files in attach mode
- Pictures attached in Chat stopped showing after Files moved
- Another device's message no longer vanishes as an "echo"
- A chat message's last actions could be out of reach
- A video that will not stream no longer flashes black and vanishes
- YouTube plays on a stock TrimUI
- Game details no longer draw over each other
- Quitting no longer writes a goroutine dump
- CrossMix's emulators, PPSSPP and RetroArch are found
- Fullscreen is one mode everywhere
- A huge download size can no longer crash the free-space message
- A config import's safety backup can no longer prune itself
- Damaged configs and patch databases stay bounded
- A backup restore reloads the design file once
- The SD-card package ships the one launcher script
- The boot guard can now roll back a bad update on a handheld without a clock
- Rolling back to a backed-up executable works while JukaHub is running
- A safety backup can no longer be deleted right after it is written
- First-run "Connect to Wi-Fi" and "Set your time zone" work on the handheld
- An alarm can no longer be silenced by a clock that ran ahead
- On a Linux computer the file servers no longer take your home folder for the SD card
- FTP folders show as folders
- An endless FTP command line can no longer exhaust memory
- A failed reinstall no longer removes the package
- Replacing an emulator core can no longer leave it missing or empty
- A buildbot index with a size column no longer reads as empty
- A game asking for a missing Java class every frame no longer grows memory
- Android games use exactly the EGL library the present layer chose
- The browser's Search works from a keyboard
- Keyboard X and Y in the video player do what the pad's X and Y do
- Footer hints that named only pad buttons now name their keys
- Missing keyboard twins added
- Holding X on the alarm list no longer flips the alarm on and off
- The controller test speaks keyboard on a keyboard
- A Wi-Fi login page no longer looks like internet
- Opening a link can no longer run a command on Windows
- An Xbox game with no launcher names the fix
- The metadata filter covers every scanner it was meant to
- Links opened in the browser from another screen load
- The video player's settings sheet answers taps where it is drawn
- A click no longer seeks a video that is not on screen
- Ctrl+Q no longer switches the screen too
- Pomodoro's keyboard matches its footer and the pad
- Notes' shortcut letters stay out of the text
- Navigation runs at the frame rate it promises
- SDL batches draw calls on the device again
- The live-builder pairing code is no longer in the repository
- An EPUB without a title no longer crashes the app
- The Hero grid fits the Brick
- An x86-only Android package is refused up front
- `errors.txt` stops growing on the card
- The handheld's Appearance page has the clock row again
- The gallery dialog uses the screen
- Home's grid matches the cards again
- B leaves Apps and Favorites
- The Windows release build no longer waits for a macOS runner
- The Windows release build reuses the previous release's compile work
- The TrimUI release build is fast too
- JukaHub-Trimui.zip no longer waits for the Box64 build, and the Remote Play helpers build faster and less often
- staticcheck is clean again
- X and Y match their labels on the TrimUI Smart Pro and Brick
- The PS Remote Play keyboard types again
- Four more panels let their keyboard have the input, and the key that opens a keyboard no longer types into it
- Charging shows in the corner
- Volume control works on the Smart Pro and the Brick
- YouTube stops leaning on a client it retired — the best current bet, not yet tried on a device
- YouTube failures say what happened, and that no API key is needed
- A google_api_key no longer slows search down
- Videos opened from a link get their title
- Remote Play says why its helper cannot run, before JukaHub quits
- Starting a stream reset Quality and Volume and erased the PSN Account-ID
- A console that got a new address from the router kept its pairing on the old one
- Embedded subtitle extraction is bounded
- Native YouTube client cooldowns survive restarts
- Whole-program audit, November 2026
- Brightness and the stick LEDs were never found on the Smart Pro or the Brick
- Joining one Wi-Fi network disabled every other saved network
- Performance mode never switched the CPU — and its restore would have left the hub at the lowest clock
- The self-update could kill its own helper
- Settings came back after Settings → Save, and some never saved at all
- Files: Delete on the ".." row deleted the parent folder
- Transfers and the phone companion
- Pausing and seeking a video could freeze the whole UI
- Input
- Games
- Browser
- Chat, Watch Party and Smart Home
- Apps
- The handheld config opened the new Home on the old grid
- Colour blends towards a darker colour came back unchanged
- A wallpaper that failed to load was retried on every frame
- Smaller fixes found on the way
- An SFTP client's `stat` of a folder described one of its children
- A damaged snapshot can no longer half-overwrite live saves
- An archive cannot write outside its folder through a link it shipped
- The search log can no longer be derived from the API key
- The parsers are fuzzed instead of only reviewed
- The browser follows a redirect, and the address bar says where it landed
- The dark blue palette now separates, and its text is readable
- The Emulators page is the same page as every other overlay
- Play Link asks for a link and plays it
- The Playtime badge list scrolls with the D-pad and the arrow keys
- The Files, Packages and Emulator cards draw real pictures
- A Brick is identified even when its firmware names no model
- Close and back are two buttons on the video player, and the windowed player answers taps
- The Wi-Fi switch no longer turns the radio off
- The Brick's Wi-Fi picker finds (and if needed starts) its supplicant
- A Brick is identified by its model code, not only by its panel
- The header stops offering an update the device already has
- Wi-Fi works on a TrimUI Brick, and on any image that ships no `wpa_cli`
- A 4:3 panel fills the screen even when the hardware cannot be named
- "Could not install ffplay" no longer fails on every attempt on the TrimUI Brick
- `ffplay` is gone from every download
- The Brick's front F1 / F2 keys do something
- The header's "Update" pill can be selected from where it is drawn
- The Podcasts list no longer extends past the screen bottom on the Brick
- Opening the Wi-Fi picker no longer answers `exit status 255`
- A cancelled quality switch puts the Quality row back on the stream that is actually playing
- Discovery asks the supplicant which interface it drives when nothing on the card names it
- Play is modal from the press, and B cancels all of it
- The Wi-Fi picker finds the radio on a device that is online
- Every JSON store that holds your work now survives a power cut and a damaged file
- The game library releases box art it is done with
- The rendered-text texture cache has a byte budget
- A launcher full of broken icons no longer grows the icon cache
- Notes, alarms and the IPTV list survive a power cut
- The reader's form controls draw glyphs the bundled font has
- An unclosed form control no longer swallows the rest of the page
- An empty field's prompt reads as a prompt
- Typing into a page's field no longer overwrites the page
- The browser opens on its start page, not on whatever the last run was reading
- The browser's bottom chips fit their labels again
- Five ways a "Wi-Fi stopped working" report turned out to be code
- A tap in the Media gallery plays the row it lands on
- The browser's toolbar and cookie strip are full-size tap targets
- The Internet Browser's toolbar chips fit their labels on both panels
- The screensaver's hint line no longer runs under the Cookies row in Settings → General
- The toolbox scan-gate test no longer races the tool it launches
- The screensaver auto-tick tests no longer depend on what earlier tests left behind
- The first-run tour's controls hint no longer runs across the card
- Buttons now measure the label they draw, so a row's derived value is neither clipped nor printed raw
- A video snap ffmpeg cannot decode is now remembered, instead of being restarted on the next frame
- The Wi-Fi picker reads the right adapter when Windows reports several
- The Package Manager shows which package is selected
- The Wi-Fi meter shows a real level on images without `/proc/net/wireless`
- The plaintext-secret warning never fired
- The handheld build no longer loses apps to a stale scene list
- Config writes are crash-safe now
- A LAN Play launch that cannot start RetroArch now keeps the underlying cause, so the failure dialog suggests reinstalling the launcher instead of…
- The intermittent `SDL_RenderReadPixels` crash in the test suite is fixed at its cause
- One touch tap on a video card in the browser resolved the video twice
- The `player-race` CI job is green again
- A CPU cap below the ceiling the firmware booted with was ignored: `raiseFrequencyCeiling` only ever wrote a higher `scaling_max_freq`, so a device…
- The Wi-Fi picker is usable by touch from the status bar: the signal meter's tap target now spans the top bar and is at least 44px wide (it was the…
- The app could appear locked after the TrimUI's power button: the stop signal killed the process before any cleanup, a running game kept the…
- Launching a library game crashed on Linux when no config was loaded: the time-lapse probe reached `getToolPath` with a nil config, which dereferenced…
- `beginGamePowerProfile` no longer logs "no cpufreq governors on this device" and shows a "Performance mode unavailable" toast on machines that have…
- The browser address-bar test queues SDL events through union-sized wrappers, so `go test -race` no longer dies in checkptr with "converted pointer…
- Two staticcheck findings in tests: a tautological tint comparison (`SA4000`) and a parsed base URL that was immediately overwritten (`SA4006`)
- Chat overlays let go of the pad when you leave the chat scene

### Removed

- The invented "social notifications" feed is gone

### Security

- The Screen Share link is view-only
- Page scripts are kept off the handheld and the LAN, and away from other sites' cookies
- The live builder can no longer be driven by a web page, a guess or a tricky design
- The live builder's pairing code file is out of the repository
- FTP now asks for a password and shares only your games, saves and media
- SFTP shares the SD card, not the whole system
- The file servers switch themselves off
- Batch files start without cmd.exe reading their names as commands
- Package installs are checked, staged and swapped whole
