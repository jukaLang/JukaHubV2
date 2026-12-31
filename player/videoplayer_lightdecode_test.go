package main

import "testing"

// A decoder that fell behind skips the frames nothing refers to at any speed,
// not only above 1x: a 720p60 stream can fall behind at 1x and in slow motion.
func TestDecoderSkipsNonReferenceFramesWhenLight(t *testing.T) {
	prev := videoLightDecode.Swap(false)
	t.Cleanup(func() { videoLightDecode.Store(prev) })

	hasArgPair := func(args []string, name, value string) bool {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == name && args[i+1] == value {
				return true
			}
		}
		return false
	}

	args := ffmpegDecoderArgs("in.mp4", nil, 1280, 720, false, 0, 59.94, false, 1)
	if hasArgPair(args, "-skip_frame", "noref") {
		t.Fatal("a normal decoder skipped frames before falling behind")
	}

	videoLightDecode.Store(true)
	args = ffmpegDecoderArgs("in.mp4", nil, 1280, 720, false, 0, 59.94, false, 1)
	if !hasArgPair(args, "-skip_frame", "noref") {
		t.Fatalf("a light decoder at 1x did not pass -skip_frame noref: %v", args)
	}
	args = ffmpegDecoderArgs("in.mp4", nil, 1280, 720, false, 0, 59.94, false, 0.5)
	if !hasArgPair(args, "-skip_frame", "noref") {
		t.Fatalf("a light decoder at 0.5x did not pass -skip_frame noref: %v", args)
	}
}
