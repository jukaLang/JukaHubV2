package main

// ramenu_unbind.go — the handheld's Menu button opens JukaHub's in-game menu
// in RetroArch games, not RetroArch's own Quick Menu.
//
// TrimUI's stock RetroArch binds Menu to its menu toggle (retroarch.cfg, or
// the pad's autoconfig profile when the config leaves it unbound). Pressing
// Menu then opens RetroArch's menu before JukaHub's pad watcher can show its
// own. So for every RetroArch game started from the library this launch clears
// the menu_toggle binding on Menu, in retroarch.cfg and in the TrimUI
// autoconfig profile (raScopeApply puts the user's values back when the game
// exits). A RetroArch menu shortcut the player chose in JukaHub's game
// hotkeys (a "menu" pick in raHotkeysPrepare) is left alone.
//
// Other emulators have their own ways of taking Menu: PPSSPP's controls.ini
// is repaired by ppssppStripGuidePause (ppsspp_trimui_setup.go), and the
// stock quick menu (trimui_osdd) is closed by firmwareOSDClose
// (gameassist_linux.go, firmwareosd.go).

import (
	"os"
)

// raMenuUnbindPlan is the scoped values that unbind RetroArch's menu toggle
// from the Menu button for one config and its autoconfig profile. Pure.
//
// Menu's code is what raPadRead finds for "menu": the pad's menu_toggle bind
// when no RetroPad button uses it (it falls back to enable_hotkey, which
// alone opens no menu, so that case changes nothing). The profile's bind is
// cleared too when it matches, since RetroArch uses the profile wherever the
// config is unbound.
func raMenuUnbindPlan(cfg, profile string) (cfgVals, profileVals []raScopeValue) {
	pad := raPadRead(cfg, profile)
	bind, ok := pad["menu"]
	if !ok || !bind.ok() {
		return nil, nil
	}
	unbind := raHotkeyBindValues("menu_toggle", raPadBind{})
	cfgBind := raPadBindIn(cfg, "input_", "menu_toggle")
	profBind := raPadBindIn(profile, "input_", "menu_toggle")
	switch {
	case cfgBind.ok() && cfgBind.same(bind):
		cfgVals = append(cfgVals, unbind...)
		// An unbound config falls back to the profile's menu_toggle: clear
		// that too so it cannot move the menu to another code.
		if profBind.ok() {
			profileVals = append(profileVals, unbind...)
		}
	case !cfgBind.ok() && profBind.ok() && profBind.same(bind):
		profileVals = append(profileVals, unbind...)
	}
	return cfgVals, profileVals
}

// raMenuUnbindPrepare is the launch hook (gameLaunchRegisterPrepare): one
// launch of RetroArch from the library. Main thread; never blocks or fails a
// launch.
func raMenuUnbindPrepare(launcher string, game libraryGame) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("hotkeys", "unbinding RetroArch's menu from Menu failed: %v", r)
		}
	}()
	if !retroArchLauncher(launcher) || nextuiIsPakLauncher(launcher) {
		return
	}
	if picks := raHotkeyPicksFor(game); picks != nil {
		if _, ok := picks["menu"]; ok {
			return // the player chose a RetroArch menu shortcut
		}
	}
	targets := raScopeTargets(raLaunchCandidates(launcher, raHotkeyCandidates()))
	for _, cfgPath := range targets {
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			continue
		}
		cfg := string(raw)
		profilePath, profile := raPadProfile(cfg, cfgPath)
		cfgVals, profVals := raMenuUnbindPlan(cfg, profile)
		if len(cfgVals) > 0 {
			if changed, err := raScopeApply(cfgPath, cfgVals); err != nil {
				logWarn("hotkeys", "cannot unbind RetroArch's menu from Menu in %s: %v", cfgPath, err)
			} else if changed {
				logDebug("hotkeys", "RetroArch menu unbound from Menu for this launch (%s)", cfgPath)
			}
		}
		if len(profVals) > 0 && profilePath != "" {
			if changed, err := raScopeApply(profilePath, profVals); err != nil {
				logWarn("hotkeys", "cannot unbind RetroArch's menu from Menu in the pad profile %s: %v", profilePath, err)
			} else if changed {
				logDebug("hotkeys", "RetroArch menu unbound from Menu in the pad profile for this launch (%s)", profilePath)
			}
		}
	}
}

func init() {
	gameLaunchRegisterPrepare(raMenuUnbindPrepare)
}
