package main

// realtimeapps.go — the hub's own real-time apps, and the frame rate they get.
//
// JukaHub draws its menus on the handheld at a 30 fps cadence that idles down
// to 24 and then 15 fps once nothing has been touched for a while
// (adaptive.go), and that is the right trade for a page of tiles: a picture
// that is still costs nothing to leave still. It is the wrong trade for the
// hub's own apps whose picture moves by itself. JukaLand's world keeps moving
// while the player stands in it — the sun crosses, the clouds drift, the
// water's edge shifts — but the screen asked for no particular frame, so the
// cadence went to its idle 24 fps and then its deep 15 as soon as a thumb
// stopped, and the world was drawn at a quarter of the screen's rate with
// nothing on screen that had got slower. The same goes for the card table,
// CHIP8 and the instruments.
//
// Two things follow from knowing which scenes are the hub's real-time apps:
//
//   - the main loop gives them a 60 fps frame budget, the same budget an HTML5
//     game gets (html5FramePace): the frame's own cost comes out of the budget
//     instead of being added on top of a menu's sleep, and a thumb at rest does
//     not slow the picture to a menu's cadence;
//   - Auto performance (autoperf.go) classes them as heavy, the way it classes
//     the Synth and HTML5 games. Read as a menu they got a menu's 1.2 GHz start
//     and 816 MHz floor, and JukaLand's frames waited on the CPU.
//
// The list is by scene name, which is what the settings name and what a test
// can set. A game or app that comes and goes — an emulator, a port, the
// browser, a video — never appears here: launching one takes the whole CPU
// through the launch profile anyway (powerprofile.go).

// The seven arcade minigames (games.go) are the same kind of picture while one
// is played: they draw into the Games screen's frames, so the flag their tick
// sets (adaptive.go's gameActive) counts here as well, and the Games screen
// with no game open stays the menu it is — the name reported is "Games".
//
// realtimeAppScenes are the hub's own apps whose picture moves by itself and
// whose frames the player follows: the world, the card table, CHIP8 and the
// instruments.
var realtimeAppScenes = map[string]string{
	"JukaLand":         "JukaLand",
	chip8SceneName:     "CHIP8",
	solitaireSceneName: "Solitaire",
	padsSceneName:      "Pads",
	synthSceneName:     "Synth",
}

// realtimeAppName names the hub's own real-time app in front ("" for any other
// screen). Event thread only: it reads the scene index the loop owns.
func realtimeAppName(config *Config) string {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return ""
	}
	return realtimeAppScenes[config.Scenes[currentSceneIndex].Name]
}

// realtimeAppActive reports whether one of them is the scene in front, or an
// arcade minigame is being played on the Games screen: the seven minigames
// draw into that scene's frames the way JukaLand draws into its own, and they
// need the same 60 fps budget and the same "draw this frame" answer
// (adaptive.go's gameActive, set by games.go). The Games screen with no game
// running is a menu like any other.
func realtimeAppActive(config *Config) bool {
	return realtimeAppLabel(config) != ""
}

// realtimeAppLabel names the app realtimeAppActive is answering for, in the
// words the settings row and the power log use: a minigame on the Games screen
// has no scene of its own, so it is "Games".
func realtimeAppLabel(config *Config) string {
	if name := realtimeAppName(config); name != "" {
		return name
	}
	if frameRateCtrl != nil && frameRateCtrl.GameActive() {
		return "Games"
	}
	return ""
}
