package main

// apkstore_verdict.go — the APK Store's honest answer for one APK.
//
// AndroidRT (docs/ANDROID.md) runs one kind of Android game: native (NDK) code
// started by NativeActivity or androidx GameActivity, with a thin Java side it
// answers itself. AndroidRT's DEX interpreter can also run a Java activity's
// startup (Tier 2): a Java/Kotlin app's own views are drawn at 60 fps and it
// runs until it calls finish(), so it is addable and playable like a native APK.
// What the runtime still has no answer for is an engine's own OpenGL surface
// through a Java View bridge, a TV app's Leanback UI, a media app's decoder
// and Mono apps; the store names those instead of promising them. Godot,
// GameMaker and SDL APKs whose engine library AndroidRT drives natively
// (GodotLib, RunnerJNILib, SDL_main) are addable like native games; Unity,
// LÖVE and Cocos2d-x still start in Java and need a View/GL bridge.
//
// So the verdict combines three readings: AndroidPak's triage (ABIs, the native
// entry, the titles it knows — androidpak.go, androidpak_titles.go), the
// manifest (the launcher activity, hasCode, android.app.lib_name) and the
// engine the library names give away. The words are the user's: what it is,
// whether it can run here, and — when it cannot — the route that works instead.
// Nothing here pretends: "try it" is as far as a verdict goes for an untested
// title, although Penguin Dash has been played on a Smart Pro.

import (
	"strconv"
	"strings"
)

// apkStoreTier is the one-word answer the row's pill shows.
type apkStoreTier int

const (
	apkTierBroken    apkStoreTier = iota // not a readable APK
	apkTierNative                        // native game: try it (experimental)
	apkTierMinecraft                     // Minecraft and its class pack (experimental)
	apkTierMaybe                         // a native entry point, but a Java start: may not get far
	apkTierJava                          // a Java/Kotlin app: its views are drawn (experimental)
	apkTierWrongCPU                      // no 64-bit ARM code (AndroidRT loads arm64-v8a only)
	apkTierSplit                         // one piece of a split app: runs only with its pieces
)

// apkStoreEntryCheck is what the native libraries said about an entry point
// AndroidRT can start (apkStoreFindEntryPoint).
type apkStoreEntryCheck int

const (
	apkEntryUnchecked apkStoreEntryCheck = iota // not looked at
	apkEntryFound                               // a library exports one
	apkEntryNone                                // every library was read; none does
	apkEntryUnknown                             // the bounded read could not cover every library
)

// canAdd reports whether "Add to Games" is offered for the tier.
func (t apkStoreTier) canAdd() bool {
	return t == apkTierNative || t == apkTierMinecraft || t == apkTierMaybe || t == apkTierJava
}

// pill is the row's short status word.
func (t apkStoreTier) pill() string {
	switch t {
	case apkTierNative:
		return "Try it"
	case apkTierMinecraft:
		return "Experimental"
	case apkTierMaybe:
		return "May not run"
	case apkTierJava:
		return "Try it"
	case apkTierWrongCPU:
		return "Wrong CPU"
	case apkTierSplit:
		return "Split APK"
	}
	return "Unreadable"
}

// tone colours the pill.
func (t apkStoreTier) tone() tbxTone {
	switch t {
	case apkTierNative:
		return tbxToneGood
	case apkTierMinecraft, apkTierMaybe, apkTierSplit, apkTierJava:
		return tbxToneWarn
	case apkTierWrongCPU:
		return tbxToneBad
	}
	return tbxToneNeutral
}

// rank orders the list: what can be tried first.
func (t apkStoreTier) rank() int {
	switch t {
	case apkTierNative:
		return 0
	case apkTierMinecraft:
		return 1
	case apkTierMaybe:
		return 2
	case apkTierJava:
		return 3
	case apkTierSplit:
		return 4
	case apkTierWrongCPU:
		return 5
	}
	return 6
}

// Engines the store recognises.
const (
	apkEngineNativeActivity = "NativeActivity"
	apkEngineGameActivity   = "GameActivity"
	apkEngineMinecraft      = "Minecraft (Bedrock)"
	apkEngineUnity          = "Unity"
	apkEngineUnreal         = "Unreal Engine"
	apkEngineGodot          = "Godot"
	apkEngineCocos          = "Cocos2d-x"
	apkEngineGameMaker      = "GameMaker"
	apkEngineLove           = "LÖVE"
	apkEngineSDL            = "SDL"
	apkEngineLibGDX         = "libGDX"
	apkEngineRenPy          = "Ren'Py"
	apkEngineFlutter        = "Flutter"
	apkEngineReactNative    = "React Native"
	apkEngineXamarin        = "Xamarin / .NET"
	apkEngineQt             = "Qt"
)

// apkEngineLibs maps a library base name to the engine it gives away. The
// order of the checks in apkStoreDetectEngine decides ties.
var apkEngineLibs = map[string]string{
	"libminecraftpe.so":     apkEngineMinecraft,
	"libunity.so":           apkEngineUnity,
	"libil2cpp.so":          apkEngineUnity,
	"libUE4.so":             apkEngineUnreal,
	"libUnreal.so":          apkEngineUnreal,
	"libgodot_android.so":   apkEngineGodot,
	"libcocos2dcpp.so":      apkEngineCocos,
	"libcocos2djs.so":       apkEngineCocos,
	"libcocos2dlua.so":      apkEngineCocos,
	"libcocos.so":           apkEngineCocos,
	"libyoyo.so":            apkEngineGameMaker,
	"liblove.so":            apkEngineLove,
	"libSDL2.so":            apkEngineSDL,
	"libgdx.so":             apkEngineLibGDX,
	"libandroidgl20.so":     apkEngineLibGDX,
	"librenpy.so":           apkEngineRenPy,
	"librenpython.so":       apkEngineRenPy,
	"libSDL3.so":            apkEngineSDL,
	"libflutter.so":         apkEngineFlutter,
	"libreactnativejni.so":  apkEngineReactNative,
	"libhermes.so":          apkEngineReactNative,
	"libmonodroid.so":       apkEngineXamarin,
	"libmonosgen-2.0.so":    apkEngineXamarin,
	"libxamarin-app.so":     apkEngineXamarin,
	"libmono-native.so":     apkEngineXamarin,
	"libxa-internal-api.so": apkEngineXamarin,
}

// apkEngineOrder is the priority when an APK carries several engines' names:
// a Unity game bundling SDL for its controller support is a Unity game.
var apkEngineOrder = []string{
	apkEngineMinecraft, apkEngineXamarin, apkEngineUnity, apkEngineUnreal, apkEngineGodot,
	apkEngineGameMaker, apkEngineLove, apkEngineCocos, apkEngineFlutter, apkEngineReactNative, apkEngineQt, apkEngineRenPy, apkEngineLibGDX, apkEngineSDL,
}

// apkMediaLibs are libraries that give a video player or streaming app away
// (mpv, VLC, ijkplayer, Media3's FFmpeg decoder, Kodi). Their verdict points
// at the route that plays films here instead (apkStoreMediaRoute).
var apkMediaLibs = map[string]bool{
	"libmpv.so":       true,
	"libvlc.so":       true,
	"libvlcjni.so":    true,
	"libijkplayer.so": true,
	"libijkffmpeg.so": true,
	"libffmpegJNI.so": true,
	"libkodi.so":      true,
}

// apkStoreMediaApp reports an APK whose libraries are a video player's.
// Pure.
func apkStoreMediaApp(libs []string) bool {
	for _, lib := range libs {
		if apkMediaLibs[lib] {
			return true
		}
	}
	return false
}

// apkStoreMediaRoute ends a streaming or video app's verdict: the route that
// plays films and shows on the handheld.
const apkStoreMediaRoute = " For films and shows, JukaHub's own Media › Movies & TV plays them here: your Jellyfin " +
	"server, the media servers on your home network (a NAS, Plex's DLNA server, Windows media sharing) and free " +
	"public-domain classics; Live TV, podcasts and the videos on the SD card are in Media too."

// apkStoreMediaScreenName is the Media card on Home (homelayout.go) and the
// title of the screen it opens (the config scene stays "Tube").
const apkStoreMediaScreenName = "Media"

// apkStoreYouTubeRoute is the route for a YouTube client that cannot run: the
// YouTube JukaHub plays itself, and the firmware that would run the app. The
// path is built from the tab labels the Media screen actually draws
// (mediaTabLabel), so the words cannot name a menu entry that is not there —
// there is no "YouTube" chip on that screen.
var apkStoreYouTubeRoute = " YouTube itself does play here: JukaHub's YouTube screen (Start → " + apkStoreMediaScreenName +
	"), on its " + mediaTabLabel(mediaTabForYou) + ", " + mediaTabLabel(mediaTabTrending) + " and " +
	mediaTabLabel(mediaTabShorts) + " tabs and in its search box, plays and downloads with yt-dlp; a youtube.com " +
	"link opens the same player straight from the Browser. Running this app itself needs a full Android firmware " +
	"for the device (gammaOS Core on a Smart Pro, gammaOS Nano on a Brick) or the Android Translation Layer, " +
	"the lightest of those and the one JukaHub can drive: install it (JUKAHUB_ATL, or Apps/AndroidTL on the " +
	"card) and the APK sheet and launch notice offer Run with ATL."

// apkStoreKnownTVApps are Android TV apps people ask for by name. Each is a
// Java/Kotlin TV interface (Leanback, the View framework) in front of Android's
// own media stack. A package here only rewords the verdict a Java-tier APK
// already gets; it never offers a launch it cannot make.
//
// SmartTube used to live here because it plays through ExoPlayer/MediaCodec,
// which AndroidRT has no hardware decoder for. Its video is now played through
// AndroidRT's MediaPlayer path (ffmpeg decoding into the app's surface), so it
// is no longer treated as screenless and runs like any other Java app.
var apkStoreKnownTVApps = []struct {
	Name     string
	Packages []string
	Why      string
}{
	{
		Name: "SmartTube",
		Packages: []string{"app.smarttube.fdroid", "org.smarttube.stable", "org.smarttube.beta",
			"com.loxi.smarttube", "com.loxi.smarttube.beta", "com.teamsmart.videomanager.tv"},
		Why: "an Android TV app: a Kotlin/Java TV interface (Android's Leanback and View framework) " +
			"over ExoPlayer and Android's MediaCodec decoder, so its screen, its input and its video all come from " +
			"the Java framework AndroidRT does not implement — there is no Leanback TV framework and no hardware " +
			"video decoder to hand it. Its native libraries, if any, are helpers; none has a NativeActivity or " +
			"GameActivity entry AndroidRT could start. The launch log names where the startup stopped.",
	},
}

// apkStoreKnownTVApp returns the named app for a manifest package ("" when the
// package is not one of them). Pure.
func apkStoreKnownTVApp(pkg string) (string, string, bool) {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" {
		return "", "", false
	}
	for _, app := range apkStoreKnownTVApps {
		for _, known := range app.Packages {
			if pkg == known {
				return app.Name, app.Why, true
			}
		}
	}
	return "", "", false
}

// apkStoreDetectEngine names the engine from the library base names (every
// ABI), the declared activities and the launcher class. dexNative reports
// that the DEX code mentions NativeActivity or GameActivity as a class, the
// sign of a thin Java subclass in front of a native game.
func apkStoreDetectEngine(libs, activities []string, launcher string, dexNative, dexGameActivity bool) string {
	found := map[string]bool{}
	for _, lib := range libs {
		if e, ok := apkEngineLibs[lib]; ok {
			found[e] = true
		}
		// Qt names its libraries per ABI: libQt6Core_arm64-v8a.so.
		if strings.HasPrefix(lib, "libQt5Core") || strings.HasPrefix(lib, "libQt6Core") {
			found[apkEngineQt] = true
		}
	}
	for _, a := range activities {
		switch {
		case strings.HasPrefix(a, "org.libsdl.app."):
			found[apkEngineSDL] = true
		case strings.HasPrefix(a, "com.badlogic."):
			found[apkEngineLibGDX] = true
		case strings.HasPrefix(a, "org.renpy."):
			found[apkEngineRenPy] = true
		case strings.HasPrefix(a, "com.unity3d.player."):
			found[apkEngineUnity] = true
		case strings.HasPrefix(a, "org.godotengine."):
			found[apkEngineGodot] = true
		case strings.HasPrefix(a, "com.yoyogames.runner."):
			found[apkEngineGameMaker] = true
		case strings.HasPrefix(a, "org.love2d."):
			found[apkEngineLove] = true
		case strings.HasPrefix(a, "org.cocos2dx."):
			found[apkEngineCocos] = true
		case strings.HasPrefix(a, "com.epicgames."):
			found[apkEngineUnreal] = true
		case strings.HasPrefix(a, "org.qtproject."):
			found[apkEngineQt] = true
		}
	}
	for _, e := range apkEngineOrder {
		if found[e] {
			return e
		}
	}
	switch {
	case launcher == "android.app.NativeActivity":
		return apkEngineNativeActivity
	case launcher == "com.google.androidgamesdk.GameActivity", dexGameActivity:
		return apkEngineGameActivity
	case dexNative:
		return apkEngineNativeActivity
	}
	return ""
}

// apkStoreJavaEngine reports whether an engine starts in Java (so AndroidRT
// cannot show it today), with the sentence that says why and what works.
// These engines need a View/GL bridge, not just startup bytecode.
func apkStoreJavaEngine(engine string) (why string, javaOnly bool) {
	switch engine {
	case apkEngineUnity:
		return "A Unity game: Unity's player starts in Java (UnityPlayerActivity) and calls back into it every frame. " +
			"AndroidRT's DEX interpreter can run Java startup but has no View/GL surface bridge for Unity's player, " +
			"so it cannot show Unity games today. If the game has a Linux build, PortMaster may carry it.", true
	case apkEngineUnreal:
		return "An Unreal Engine game: Unreal's Android build runs from its own Java activity with heavy Java glue " +
			"and a View/GL surface bridge, which AndroidRT does not have.", true
	case apkEngineGodot:
		return "A Godot game: Godot's Android export starts in Java (GodotApp) around libgodot_android.so. The store " +
			"found no Godot engine library with the GodotLib natives in this APK's 64-bit ARM libraries, so AndroidRT " +
			"would only run the Java shell, which has no View/GL bridge. Godot games usually have a PC build, and the " +
			"Linux arm64 export runs on the handheld through PortMaster.", true
	case apkEngineGameMaker:
		return "A GameMaker game: GameMaker's Android runner starts in Java (RunnerActivity) around libyoyo.so. The " +
			"store found no libyoyo.so with RunnerJNILib's natives in this APK's 64-bit ARM libraries, so AndroidRT " +
			"would only run the Java shell. PortMaster's GMLoader runs a number of GameMaker games from their Android " +
			"APK on Linux handhelds — check PortMaster for this one.", true
	case apkEngineLove:
		return "A LÖVE game: LÖVE for Android is a Java app around the game's .love file. LÖVE for Linux runs .love " +
			"games directly (PortMaster carries it).", true
	case apkEngineCocos:
		return "A Cocos2d-x game: it starts in Java (Cocos2dxActivity) and draws through the Java View/GL bridge, " +
			"which AndroidRT does not provide.", true
	case apkEngineRenPy:
		return "A Ren'Py visual novel: Ren'Py runs on SDL2 and an embedded CPython interpreter and starts in Java " +
			"(org.renpy.android.PythonSDLActivity). AndroidRT has no Python/SDL Java bridge, so it cannot run " +
			"Ren'Py titles today. Ren'Py games usually ship a Linux build, which PortMaster runs on this handheld.", true
	case apkEngineLibGDX:
		return "A libGDX game: libGDX starts in Java (AndroidApplication) and drives OpenGL ES through the Java " +
			"GL bindings. AndroidRT can run its Java startup and DEX bytecode, but it has no Android View/GL surface " +
			"bridge yet, so it cannot show the game today. libGDX games usually have a desktop (Linux) build.", true
	case apkEngineSDL:
		return "An SDL game: SDL's Android port starts in Java (SDLActivity). The store found no SDL library with " +
			"SDL_main or SDLActivity's native entry in this APK's 64-bit ARM libraries, so AndroidRT would only run " +
			"the Java shell. The same game's Linux build is the better route — many SDL games are in PortMaster.", true
	case apkEngineFlutter:
		return "A Flutter app: its UI runs on Android's Java View framework, which AndroidRT does not have.", true
	case apkEngineReactNative:
		return "A React Native app: it runs JavaScript on Android's Java View framework, which AndroidRT does not have.", true
	case apkEngineXamarin:
		return "A Xamarin/.NET app: its code is C# run by Mono inside a Java app. AndroidRT runs native code and " +
			"Java startup bytecode, not Mono.", true
	case apkEngineQt:
		return "A Qt app: Qt for Android starts in Java (QtActivity), and its window, input and sound go through " +
			"Android's Java View framework, which AndroidRT does not have. A Linux build of the same app for 64-bit " +
			"ARM (aarch64), where one exists, is the route on this handheld.", true
	}
	return "", false
}

// apkStoreEngineRunnable reports whether AndroidRT has a native driver for
// the engine (Godot's GodotLib, GameMaker's libyoyo RunnerJNILib and SDL's
// SDL_main). The engine library must also have been found in the APK
// (EngineReady): the engine label alone can be a helper library.
func apkStoreEngineRunnable(engine string) bool {
	switch engine {
	case apkEngineGodot, apkEngineGameMaker, apkEngineSDL:
		return true
	}
	return false
}

// apkStoreVerdictInput is everything the verdict reads.
type apkStoreVerdictInput struct {
	TriageErr   string   // inspectAndroidPak's refusal, "" when it accepted the APK
	ManifestErr string   // the manifest decoder's error
	ABIs        []string // every lib/<abi> the APK ships
	ChosenABI   string   // the ABI triage would run ("" when it refused)
	Minecraft   bool     // triage recognised Minecraft
	Engine      string
	// EngineReady marks an engine APK whose engine library (GodotLib,
	// GameMaker's libyoyo or SDL's native entry) was found in the chosen ABI,
	// so AndroidRT can drive the engine's native start instead of the Java
	// shell.
	EngineReady bool
	HasCode     bool
	Launcher    string
	// Activities is every declared activity class, for the native-activity
	// prefix heuristic in strongNativeSignals.
	Activities []string
	MinSDK     int
	// Split names the piece when the file is one part of a split app;
	// SplitsRequired marks the base part of one.
	Split          string
	SplitsRequired bool
	// Entry is what the libraries said about an entry point (checked for an
	// APK with native code and a Java start).
	Entry apkStoreEntryCheck
	// Media marks a video player or streaming app (apkStoreMediaApp): a
	// verdict that it cannot run ends with the route that plays films here.
	Media bool
	// JavaOnly marks an APK with classes.dex and no native libraries:
	// AndroidRT runs its Java activity and draws the views it builds.
	JavaOnly bool
	// Package is the manifest's package name, for an app the store knows by
	// name (apkStoreKnownTVApps).
	Package string
}

// apkJavaVerdict is the one-line answer for every Java/Kotlin APK. It must stay
// in step with the pill ("Try it") and the docs: the app runs and draws the
// views it builds. Where the store knows it cannot — an engine's GL surface, a
// TV app, a media app, Mono — the explanation says so and the launch asks first.
const apkJavaVerdict = "Java app — try it (experimental)"

// apkJavaDrawsWhy explains the Java tier for a plain Android app: what the
// runtime does with it, and the one thing it still cannot draw.
const apkJavaDrawsWhy = "It has no native code: the whole app is Java/Kotlin bytecode, so AndroidRT runs the activity " +
	"itself. The screen it builds from Android views — in code or from an XML layout — is drawn at 60 fps, a WebView " +
	"and a video view are drawn by JukaHub, and it keeps running until it calls finish(). What it has no answer for is " +
	"an app that draws through its own OpenGL surface (Unity, Godot, LÖVE, GameMaker); the launch log names where it " +
	"stopped."

// apkStoreSplitWhy explains a split piece: it cannot run, and what to get
// instead.
func apkStoreSplitWhy(in apkStoreVerdictInput) string {
	what := "This is the base piece of an app that was installed as a bundle: its native libraries and other " +
		"resources live in separate split_config.… APKs beside it, so on its own it cannot start."
	if in.Split != "" {
		what = "This is one piece (\"" + in.Split + "\") of an app that was installed as a bundle: it holds only part " +
			"of the app — some libraries or resources — and the app's code is in its base.apk."
	}
	return what + " AndroidRT needs the whole game in one APK. Get a single (universal) APK instead: some games publish " +
		"one, and a tool that merges split APKs (such as APKEditor's merge command) can make one from the pieces you own."
}

// LauncherShort is the activity class without its package prefix, for a
// verdict sentence that stays readable on a small screen.
func (in apkStoreVerdictInput) LauncherShort() string {
	launcher := strings.TrimSpace(in.Launcher)
	if launcher == "" {
		return "a Java activity"
	}
	if i := strings.LastIndex(launcher, "."); i >= 0 && i+1 < len(launcher) {
		return launcher[i+1:]
	}
	return launcher
}

// strongNativeSignals reports whether an APK whose entry the store could not
// fully confirm (apkEntryUnknown) still looks enough like a native game to
// offer a try. This is a heuristic for APKs where the bounded library read
// was too small to confirm an entry in every library, but the rest of the APK
// strongly suggests a native game.
func strongNativeSignals(in apkStoreVerdictInput) bool {
	if in.ChosenABI != "arm64-v8a" {
		return false
	}
	// hasCode false is the strongest single signal: the APK ships no DEX at
	// all, so it is pure native (the kind AndroidRT is built for).
	if !in.HasCode {
		return true
	}
	// A NativeActivity or GameActivity launcher is a strong signal even with
	// DEX (thin Java glue whose activity is the native activity).
	if in.Launcher == "android.app.NativeActivity" || in.Launcher == "com.google.androidgamesdk.GameActivity" {
		return true
	}
	// Known native-activity activity prefixes (a NativeActivity subclass whose
	// name starts with a known native-activity namespace) are a strong signal.
	for _, a := range in.Activities {
		if strings.HasPrefix(a, "org.libsdl.app.") ||
			strings.HasPrefix(a, "org.anddev.") ||
			strings.HasPrefix(a, "com.android.game") ||
			strings.HasPrefix(a, "android.app.") {
			return true
		}
	}
	return false
}

// apkStoreVerdict returns the tier, the one-line verdict and the explanation.
// A video or streaming app that cannot run is told where films play instead.
func apkStoreVerdict(in apkStoreVerdictInput) (apkStoreTier, string, string) {
	tier, verdict, why := apkStoreVerdictFor(in)
	if tier != apkTierJava {
		return tier, verdict, why
	}
	// A named Android TV app is more than "some Java app": the store says
	// what the app is, why AndroidRT cannot show it, and where YouTube plays.
	if name, text, ok := apkStoreKnownTVApp(in.Package); ok {
		return tier, verdict, name + ": " + text + apkStoreYouTubeRoute
	}
	if in.Media {
		why += apkStoreMediaRoute
	}
	return tier, verdict, why
}

// apkStoreVerdictScreenless reports whether a Java-tier APK is one the store
// knows cannot put a screen up: a game engine that draws through its own OpenGL
// surface (Unity, Godot, LÖVE, GameMaker, SDL's Java shell), an Android TV app's
// Leanback UI, a media app with no decoder behind it, or a Mono/Xamarin app whose
// framework is missing. A plain Java/Kotlin app is not one of these: it draws the
// views it builds, so the launch gate lets it start straight away.
func apkStoreVerdictScreenless(in apkStoreVerdictInput) bool {
	if tier, _, _ := apkStoreVerdictFor(in); tier != apkTierJava {
		return false
	}
	if name, _, ok := apkStoreKnownTVApp(in.Package); ok {
		// SmartTube plays its video through AndroidRT's MediaPlayer path
		// (ffmpeg into the app's surface) now, so it is not screenless.
		if name == "SmartTube" {
			return false
		}
		return true
	}
	if in.Media {
		return true
	}
	lower := strings.ToLower(in.TriageErr)
	if strings.Contains(lower, "xamarin") || strings.Contains(lower, "mono") {
		return true
	}
	if _, javaOnly := apkStoreJavaEngine(in.Engine); javaOnly {
		return true
	}
	return false
}

// apkStoreVerdictFor is the verdict before the media route is added.
func apkStoreVerdictFor(in apkStoreVerdictInput) (apkStoreTier, string, string) {
	// A split piece first: the base piece has no libraries, which triage would
	// otherwise call a Java app, and a library piece has no app at all.
	if in.Split != "" || in.SplitsRequired {
		return apkTierSplit, "One piece of a split APK — can't run on its own", apkStoreSplitWhy(in)
	}
	// A readable manifest is the identity every later step needs: a Java-only
	// library set must not turn a corrupt manifest into a Java app.
	if in.ManifestErr != "" {
		return apkTierBroken, "Cannot be prepared", "Its AndroidManifest.xml could not be read: " + in.ManifestErr +
			". The APK may be damaged; re-download it from its source."
	}
	if in.JavaOnly {
		return apkTierJava, apkJavaVerdict, apkJavaDrawsWhy
	}
	if in.TriageErr != "" {
		lower := strings.ToLower(in.TriageErr)
		switch {
		case strings.Contains(lower, "open apk"), strings.Contains(lower, "not an apk"):
			return apkTierBroken, "Not a readable APK", "The file could not be read as an Android package: " + in.TriageErr + "."
		case strings.Contains(lower, "no classes.dex"), strings.Contains(lower, "not an android app"):
			return apkTierBroken, "Not an Android app", "The package has no native libraries and no `classes.dex`, so there is nothing AndroidRT could start: " + in.TriageErr + "."
		case strings.Contains(lower, "xamarin"), strings.Contains(lower, "mono"):
			return apkTierJava, apkJavaVerdict, in.TriageErr + "."
		case strings.Contains(lower, "no native libraries"):
			return apkTierJava, apkJavaVerdict, apkJavaDrawsWhy
		case strings.Contains(lower, "minecraft"):
			return apkTierWrongCPU, "Wrong build for the handheld", in.TriageErr + "."
		case strings.Contains(lower, "no abi"):
			abis := strings.Join(in.ABIs, ", ")
			if abis == "" {
				abis = "another CPU"
			}
			return apkTierWrongCPU, "Wrong CPU (" + abis + " only)",
				"Its native code is built for " + abis + " only — usually a PC-emulator build. AndroidRT runs 64-bit ARM " +
					"(arm64-v8a) code; look for the arm64-v8a version of this APK."
		}
		return apkTierBroken, "Cannot be prepared", in.TriageErr + "."
	}
	if in.Minecraft {
		return apkTierMinecraft, "Minecraft class pack (experimental)", "AndroidRT answers Minecraft's Java side with its own " +
			"class pack. The store, the license check and Xbox Live answer as unavailable (never as granted), so a Google " +
			"Play build may refuse to start without its license. It needs OpenGL ES 3.0 and most of the 1 GB of RAM " +
			"(docs/ANDROID-MINECRAFT.md)."
	}
	// A manifest that actually launches NativeActivity or GameActivity is a
	// stronger signal than a bundled engine library. For example, a native
	// game can ship libSDL2.so but never use SDLActivity's Java start. AndroidRT
	// can attempt that APK; classifying it as a Java-only SDL app hid Play.
	// But an engine label (SDL, Unity, Godot, GameMaker, LÖVE, Cocos2d-x, Unreal,
	// Flutter, React Native, Xamarin, Qt) is informational: the APK ships that
	// engine's library as a helper. If the store found a native entry point the
	// runner can start directly (importantlyEntryFound), the engine does not make
	// the APK unloadable — AndroidRT skips the Java start and calls the native
	// entry. Only when no native entry was found does the "Java-only engine"
	// classification make the APK unloadable.
	nativeStart := in.Launcher == "android.app.NativeActivity" || in.Launcher == "com.google.androidgamesdk.GameActivity"
	engineStart := in.EngineReady && apkStoreEngineRunnable(in.Engine)
	if engineStart && in.ChosenABI != "" && in.ChosenABI != "arm64-v8a" {
		return apkTierWrongCPU, "32-bit build only (" + in.ChosenABI + ")", "Its native code is 32-bit ARM (" +
			in.ChosenABI + ") only. AndroidRT loads 64-bit (arm64-v8a) libraries only, so it cannot start this build — " +
			"look for the 64-bit (arm64-v8a) APK of the same game."
	}
	if why, javaOnly := apkStoreJavaEngine(in.Engine); javaOnly && !nativeStart && !engineStart && in.Entry != apkEntryFound {
		return apkTierJava, apkJavaVerdict, why
	}
	// Triage falls back to 32-bit libraries when there are no 64-bit ones, but
	// AndroidRT's loader refuses 32-bit ELF outright (androidrt/src/elfdyn.c).
	if in.ChosenABI != "" && in.ChosenABI != "arm64-v8a" {
		return apkTierWrongCPU, "32-bit build only (" + in.ChosenABI + ")", "Its native code is 32-bit ARM (" +
			in.ChosenABI + ") only. AndroidRT loads 64-bit (arm64-v8a) libraries only, so it cannot start this build — " +
			"look for the 64-bit (arm64-v8a) APK of the same game."
	}
	if nativeStart {
		detail := ""
		if in.Engine != "" && in.Engine != apkEngineNativeActivity && in.Engine != apkEngineGameActivity {
			detail = " It also includes " + in.Engine + " libraries."
		}
		return apkTierNative, "Native APK — try it (experimental)", "Its launcher starts native code (" + in.Launcher +
			")." + detail + " AndroidRT has rendered a native game on a Smart Pro, but each APK needs its own test; " +
			"the launch log names what is missing."
	}
	if engineStart {
		note := ""
		if in.MinSDK > 28 {
			note = " It asks for a newer Android (API " + strconv.Itoa(in.MinSDK) + ") than the Android 9 (API 28) " +
				"AndroidRT reports; many native games ignore the manifest minSdk at runtime, so it may still run — " +
				"the launch log says."
		}
		switch in.Engine {
		case apkEngineGodot:
			return apkTierNative, "Godot game — try it (experimental)", "Its launcher is Godot's Java shell, and its " +
				"library exports GodotLib's natives, which AndroidRT drives directly instead of interpreting the Java " +
				"shell. Godot games have started on a PC test host; each APK still needs its own test on the handheld — " +
				"the launch log names what is missing." + note
		case apkEngineGameMaker:
			return apkTierNative, "GameMaker game — try it (experimental)", "Its library is GameMaker's native runner " +
				"(libyoyo.so), which AndroidRT calls directly instead of running RunnerActivity's Java. A host harness " +
				"has driven its native loop; no real GameMaker title has been confirmed on a handheld yet — the launch " +
				"log names what is missing." + note
		case apkEngineSDL:
			return apkTierNative, "SDL game — try it (experimental)", "Its launcher is SDL's Java activity and its " +
				"library exports SDL_main, so AndroidRT starts SDL_main through its own SDLActivity side. SDL2 games " +
				"have started on a PC test host; each APK still needs its own test — the launch log names what is " +
				"missing." + note
		}
	}
	note := ""
	if in.MinSDK > 28 {
		note = " It asks for a newer Android (API " + strconv.Itoa(in.MinSDK) + ") than the Android 9 (API 28) AndroidRT " +
			"reports; many native games ignore the manifest minSdk at runtime, so it may still run — the launch log says."
	}
	switch {
	case !in.HasCode:
		engine := in.Engine
		if engine == "" {
			engine = "no Java code"
		}
		return apkTierNative, "Native APK — try it (experimental)", "It starts in native code (" + engine + "), the kind " +
			"of APK AndroidRT is built for. Penguin Dash has run on a Smart Pro; this APK still needs its own test. " +
			"If it stops, the launch log says what is missing." + note
	}
	launcher := in.Launcher
	if launcher == "" {
		launcher = "a Java activity"
	}
	switch in.Entry {
	case apkEntryNone:
		// The native tier never runs the Java start: it calls a native entry
		// point, and a library without one is a helper for Java code (runner.c).
		return apkTierJava, apkJavaVerdict, "It starts in " + launcher +
			", and its native libraries are helpers for that Java code: none of them has the NativeActivity or " +
			"GameActivity entry point AndroidRT starts a game from. The DEX interpreter runs the Java startup and " +
			"draws the views it builds, but a full Android firmware is still the sure route for this one."
	case apkEntryFound:
		return apkTierNative, "Native entry found — try it (experimental)", "One of its libraries has a NativeActivity or " +
			"GameActivity entry point, so AndroidRT can start it even though the app's launcher is " + launcher +
			". AndroidRT skips that Java start and calls the native entry directly; the game may work or may stop early, " +
			"and trying it is safe — press Play and the launch log names what it asked for." + note
	case apkEntryUnknown:
		// The bounded library read could not confirm an entry point for every
		// library (the libraries were too large). If the rest of the APK strongly
		// looks like a native game, offer to try it anyway — the runner will load
		// the libraries and the launch log will say quickly whether there is an
		// entry point it can start (or none, and the log says so).
		if strongNativeSignals(in) {
			return apkTierNative, "Native game — try it (entry not fully checked)",
				"The store could not read every library to confirm a NativeActivity or GameActivity entry " +
					"point, but the APK otherwise looks like a native game: arm64-v8a native code, " +
					in.LauncherShort() + ". AndroidRT can try to start it — if there is an entry point the runner " +
					"can start, the game runs; if there is none, the launch stops at once and its log says so." + note
		}
		return apkTierMaybe, "Native code, Java start — may not run", "It ships native libraries but starts in " + launcher +
			", and the store could not read every library to look for the NativeActivity or GameActivity entry point " +
			"AndroidRT starts a game from. If there is none, the launch stops at once and its log says so." + note
	}
	return apkTierMaybe, "Native code, Java start — may not run", "It ships native libraries but starts in " + launcher +
		", and the store could not read every library to look for the NativeActivity or GameActivity entry point " +
		"AndroidRT starts a game from. If there is none, the launch stops at once and its log says so." + note
}
