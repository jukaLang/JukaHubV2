//go:build !linux

package main

// jukalinux_camera_other.go — no camera device source on this system. The
// Camera window still lists nothing and says so; the rest of the app, its
// decoding and its picture saving are the same on every build.

import "errors"

func platformCameraOpen(path string) (jlxCameraSource, error) {
	return nil, errors.New("camera preview needs Linux")
}
