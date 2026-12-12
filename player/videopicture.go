package main

// videopicture.go — Picture: Fit or Fill.
//
// A picture whose shape is not the player's keeps its own shape by default:
// a 4:3 clip is letterboxed, a Short is pillarboxed. Fill (a TV's "zoom to
// fill", and one of SmartTube's picture choices) draws the picture over the
// whole frame instead and crops the edges that fall outside it, so a film with
// black bars or an old square recording fills a handheld screen.
//
// The choice is saved in the user config (video_picture: "fit" or "fill") and
// reached from the settings sheet's Picture row. The geometry is one pure
// function (videoFrameRects) shared by the player's window, the floating mini
// window and full screen, and it falls back to the whole box for a picture of
// unknown size, so a missing size never hides the video.

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// videoPictureKey is the Custom value the choice lives in.
const videoPictureKey = "video_picture"

// videoPictureFillFromCustom reads the choice out of a Custom map. Unset or
// anything that is not "fill" is fit, which is what the player always drew.
func videoPictureFillFromCustom(custom map[string]interface{}) bool {
	s, ok := customString(custom, videoPictureKey)
	if !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(s), "fill")
}

// videoPictureFill reports whether the picture should fill the frame.
func videoPictureFill() bool {
	if appConfig == nil {
		return false
	}
	return videoPictureFillFromCustom(appConfig.Variables.Custom)
}

// videoPictureSet saves the choice with the user config.
func videoPictureSet(fill bool) {
	if appConfig == nil {
		return
	}
	if appConfig.Variables.Custom == nil {
		appConfig.Variables.Custom = map[string]interface{}{}
	}
	value := "fit"
	if fill {
		value = "fill"
	}
	appConfig.Variables.Custom[videoPictureKey] = value
	saveUserConfigDebounced(userConfigFromVariables(appConfig))
}

// videoPictureRowLabel is the settings sheet's Picture row.
func videoPictureRowLabel() string {
	if videoPictureFill() {
		return "Picture: Fill"
	}
	return "Picture: Fit"
}

// videoFrameRects is where a vw×vh picture is drawn inside box. Fit returns the
// letterboxed rect and no crop: the whole texture, its own shape. Fill returns
// the whole box and the middle of the texture with the box's shape, so the
// edges that do not fit are cropped rather than squeezed. An unknown size keeps
// the whole box, as before.
func videoFrameRects(box sdl.Rect, vw, vh int32, fill bool) (sdl.Rect, *sdl.Rect) {
	if box.W <= 0 || box.H <= 0 || vw <= 0 || vh <= 0 {
		return box, nil
	}
	if fill {
		src := mediaCoverCrop(vw, vh, box.W, box.H)
		return box, &src
	}
	return mediaFitRect(box, vw, vh), nil
}

// videoPictureToggle flips the choice and says what it became, for the row and
// for a press on the picture.
func videoPictureToggle() bool {
	fill := !videoPictureFill()
	videoPictureSet(fill)
	if fill {
		ShowToast("Picture fills the screen", ToastKindInfo)
	} else {
		ShowToast("Picture fits the screen", ToastKindInfo)
	}
	return fill
}

// videoPictureSummary is the quiet line the sheet shows while the row is
// selected: what the two choices do to the picture.
func videoPictureSummary() string {
	if videoPictureFill() {
		return "Fill zooms the picture to the screen and crops the edges that fall outside"
	}
	return "Fit keeps the whole picture, with bars beside it when its shape differs"
}
