package main

// ps2_vulkan_env.go — a PS2 start is given the Vulkan loader in
// <data>/ps2-vulkan-probe.
//
// The firmware's libvulkan.so.1 on the PowerVR handhelds lacks
// vkEnumerateInstanceVersion, and ARMSX2 then finds no graphics API it can use
// (ps2_vulkan_stage.go has the whole story). A loader that has it, with a
// manifest naming the firmware's PowerVR driver, passes ARMSX2's Vulkan 1.1
// instance and display check: this file puts that folder first on RetroArch's
// library path and points the loader at the manifest. JukaHub stages the
// folder itself since 2026-12-10 (ps2_vulkan_stage.go); one put there by hand
// before that is used the same way. Only direct PS2 core launches get it.

import (
	"os"
	"os/exec"
	"path/filepath"
)

const ps2VulkanProbeFolder = "ps2-vulkan-probe"

// ps2VulkanPrepareLaunch runs after screenChildEnv restored the firmware's
// environment and once the launch knows whether RetroArch starts on JukaHub's
// C library (onRuntime: raGlibcApply's answer, which changes the command and
// leaves the environment alone — the wrapper it starts keeps cmd.Env and puts
// its LD_LIBRARY_PATH after the runtime's own folder). It returns a line for
// the launch card and its report saying which Vulkan loader the start was
// given, "" for a start that is not ARMSX2's or has nothing to say. Main
// thread.
func ps2VulkanPrepareLaunch(launcher string, cmd *exec.Cmd, onRuntime bool) string {
	ps2VulkanApplied.Store(false)
	if cmd == nil || ps2SoC() == "" || !ps2IsCore(launcher) {
		return ""
	}
	dir := ps2VulkanDir()
	if dir == "" {
		logWarn("library", "PS2: cannot find the private data folder for Vulkan")
		return ""
	}
	manifest := filepath.Join(dir, ps2VulkanManifestName)
	if !ps2VulkanComplete(dir) {
		if want, why := ps2VulkanWanted(); want {
			logWarn("library", "PS2: private Vulkan loader is not staged; using the firmware's library, which ARMSX2 cannot draw with (%s)", why)
			return "Vulkan: the firmware's own loader, which ARMSX2 cannot use (" + why + "); JukaHub's newer one is not on the card yet"
		}
		logInfo("library", "PS2: private Vulkan loader is not staged; using the firmware's library")
		return ""
	}
	what := "a Vulkan loader put in " + dir + " by hand"
	if m, ours := ps2VulkanReadMarker(dir); ours {
		// Ubuntu's build of the loader needs Ubuntu's glibc: on the firmware's
		// own it would not load, and RetroArch would be left with no Vulkan at
		// all instead of the firmware's.
		if !onRuntime {
			logWarn("library", "PS2: JukaHub's Vulkan loader is on the card, but this start's RetroArch runs on the firmware's C library, which cannot load it; using the firmware's library")
			return "Vulkan: the firmware's own loader (JukaHub's needs RetroArch on JukaHub's C library, and this start runs on the firmware's)"
		}
		icd, err := ps2VulkanRefreshManifest(dir, m)
		if err != nil {
			logWarn("library", "PS2: JukaHub's Vulkan loader is not used: %v", err)
			return "Vulkan: the firmware's own loader (JukaHub's is not used: " + err.Error() + ")"
		}
		what = "Ubuntu's " + m.Package + " " + m.Version + " with the firmware's driver " + icd
	}
	env := cmd.Env
	if env == nil {
		env = os.Environ()
	}
	old, _ := childEnvLookup(env, "LD_LIBRARY_PATH")
	libs := dir
	if old != "" {
		libs += ":" + old
	}
	env = childEnvWithout(env, "LD_LIBRARY_PATH")
	env = append(env, "LD_LIBRARY_PATH="+libs)
	// The modern loader accepts either name. Set both to the same app-local
	// manifest so an inherited VK_DRIVER_FILES cannot override this ICD.
	env = childEnvWithout(childEnvWithout(env, "VK_ICD_FILENAMES"), "VK_DRIVER_FILES")
	env = append(env, "VK_ICD_FILENAMES="+manifest, "VK_DRIVER_FILES="+manifest)
	// What the loader itself cannot do — a manifest it will not read, a driver
	// it cannot open — goes to RetroArch's output, which the launch card's
	// report carries ("What the launcher printed"). Errors and warnings only.
	if _, set := childEnvLookup(env, "VK_LOADER_DEBUG"); !set {
		env = append(env, "VK_LOADER_DEBUG=error,warn")
	}
	cmd.Env = env

	// RetroArch must let the core switch to Vulkan and present on the launch
	// thread. Apply these settings after the other launch tuning, through the
	// journal that restores the player's config when RetroArch exits.
	values := []raScopeValue{
		{Key: "driver_switch_enable", Value: "true"},
		{Key: "video_threaded", Value: "false"},
	}
	targets := raScopeTargets(raLaunchCandidates(launcher, raTuneCandidates()))
	if len(targets) == 0 {
		logWarn("library", "PS2: private Vulkan loader staged, but no RetroArch config found for launch settings")
	}
	for _, path := range targets {
		if _, err := raScopeApply(path, values); err != nil {
			logWarn("library", "PS2: cannot set Vulkan launch settings in %s: %v", path, err)
		}
	}
	// An existing core override is read after retroarch.cfg. Change only keys
	// it already defines, so the base config remains authoritative otherwise.
	if len(targets) > 0 {
		if raw, err := os.ReadFile(targets[0]); err == nil {
			override := filepath.Join(raTuneMenuConfigDir(string(raw), targets[0]), ps2CoreConfigName, ps2CoreConfigName+".cfg")
			if opt, err := os.ReadFile(override); err == nil {
				var held []raScopeValue
				for _, value := range values {
					if _, present := raConfigGet(string(opt), value.Key); present {
						held = append(held, value)
					}
				}
				if len(held) > 0 {
					if _, err := raScopeApply(override, held); err != nil {
						logWarn("library", "PS2: cannot set Vulkan launch settings in %s: %v", override, err)
					}
				}
			}
		}
	}
	ps2VulkanApplied.Store(true)
	logInfo("library", "PS2: app-local Vulkan loader, IMG ICD, and RetroArch launch settings prepared: %s (%s)", dir, what)
	return "Vulkan: JukaHub's loader folder is first on RetroArch's library path (" + what + ")"
}
