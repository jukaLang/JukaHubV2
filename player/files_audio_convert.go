package main

// files_audio_convert.go — Convert audio in Files.
//
// The action sheet offers "Convert to MP3" and "Convert to OGG" for one .wav,
// and "Convert to OGG" and "Convert to WAV" for one .mp3. The output is written
// beside the source with a free numbered name, so no existing file is replaced.
//
// ffmpeg does the work, in the background: the render loop keeps painting while
// a long recording converts, the activity strip carries a chip with a cancel
// button, and the finished job relists the folder and puts the cursor on the
// new file. Only one conversion runs at a time; a second one would compete for
// the handheld's CPU and write the same temporary names.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// Numbered past files_manager.go's kinds and the other Files extensions
	// (ZIP 1010, DOS 1000, Open with 1100, checksums 1300).
	feActAudioMP3  feActionKind = 1400
	feActAudioOGG  feActionKind = 1401
	feActAudioWAV  feActionKind = 1402
	feActPitchUp   feActionKind = 1403
	feActPitchDown feActionKind = 1404
	feActPmpRun    feActionKind = 1405

	feAudioTempPattern = ".jukahub-audio-*.part"
)

// feAudioFormat is one of the three target formats.
type feAudioFormat string

const (
	feAudioMP3 feAudioFormat = "mp3"
	feAudioOGG feAudioFormat = "ogg"
	feAudioWAV feAudioFormat = "wav"
)

// feAudioConvertActions returns the conversion rows for the selection. Only one
// WAV or MP3 file is accepted: the four directions the feature promises are
// unambiguous then, and a mixed selection would need a target that suits both.
func feAudioConvertActions(targets []FileEntry) []feAction {
	if len(targets) != 1 {
		return nil
	}
	target := targets[0]
	if target.IsDir || target.Name == ".." {
		return nil
	}
	var formats []feAudioFormat
	switch strings.ToLower(filepath.Ext(target.Name)) {
	case ".wav":
		formats = []feAudioFormat{feAudioMP3, feAudioOGG}
	case ".mp3":
		formats = []feAudioFormat{feAudioOGG, feAudioWAV}
	default:
		return nil
	}
	busy := feAudioConvertBusy()
	actions := make([]feAction, 0, len(formats))
	for _, format := range formats {
		detail := "beside the original"
		if busy {
			detail = "one conversion at a time"
		}
		actions = append(actions, feAction{
			Kind:    feAudioActionKind(format),
			Label:   "Convert to " + strings.ToUpper(string(format)),
			Detail:  detail,
			Enabled: !busy,
		})
	}
	return actions
}

// feAudioActionKind maps a format to its sheet row.
func feAudioActionKind(format feAudioFormat) feActionKind {
	switch format {
	case feAudioMP3:
		return feActAudioMP3
	case feAudioOGG:
		return feActAudioOGG
	default:
		return feActAudioWAV
	}
}

// feAudioFormatForAction maps a sheet row back to its format.
func feAudioFormatForAction(kind feActionKind) (feAudioFormat, bool) {
	switch kind {
	case feActAudioMP3:
		return feAudioMP3, true
	case feActAudioOGG:
		return feAudioOGG, true
	case feActAudioWAV:
		return feAudioWAV, true
	}
	return "", false
}

// feAudioSourceFormat reports whether a file is one of the two source types.
func feAudioSourceFormat(path string) (feAudioFormat, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav":
		return feAudioWAV, true
	case ".mp3":
		return feAudioMP3, true
	}
	return "", false
}

// feAudioPitchActions offers one-semitone pitch shifts for one WAV or MP3 file.
func feAudioPitchActions(targets []FileEntry) []feAction {
	if len(targets) != 1 {
		return nil
	}
	target := targets[0]
	if target.IsDir || target.Name == ".." {
		return nil
	}
	if _, ok := feAudioSourceFormat(target.Path); !ok {
		return nil
	}
	busy := feAudioConvertBusy()
	actions := []feAction{
		{Kind: feActPitchUp, Label: "Pitch up 1 semitone", Detail: feAudioPitchDetail(busy), Enabled: !busy},
		{Kind: feActPitchDown, Label: "Pitch down 1 semitone", Detail: feAudioPitchDetail(busy), Enabled: !busy},
	}
	return actions
}

func feAudioPitchDetail(busy bool) string {
	if busy {
		return "one audio job at a time"
	}
	return "beside the original"
}

// feAudioPitchStart checks the file and ffmpeg, picks a free output name and
// starts one background pitch-shift job.
func feAudioPitchStart(source string, semitones int) bool {
	format, ok := feAudioSourceFormat(source)
	if !ok {
		showToast("Pitch shift one .wav or .mp3 file at a time", ToastInfo())
		return false
	}
	info, err := os.Stat(source)
	if err != nil || !info.Mode().IsRegular() {
		showToast("Cannot read "+filepath.Base(source), ToastError())
		return false
	}
	if feAudioConvertBusy() {
		showToast("Wait for the current audio job to finish", ToastInfo())
		return false
	}
	if _, ok := checkToolPresence("ffmpeg"); !ok {
		showToast("Pitch shifting needs ffmpeg — install it in Tools", ToastWarn())
		return false
	}
	target, err := feAudioPitchTargetPath(source, semitones)
	if err != nil {
		showToast("Cannot make the output name: "+err.Error(), ToastError())
		return false
	}
	job := feAudioJob{Source: source, Target: target, Format: format, Pitch: semitones}
	ctx, cancel := context.WithCancel(context.Background())
	feAudio.mu.Lock()
	if feAudio.active || feAudio.outcome != nil {
		feAudio.mu.Unlock()
		cancel()
		showToast("Wait for the current audio job to finish", ToastInfo())
		return false
	}
	feAudio.active = true
	feAudio.job = job
	feAudio.cancel = cancel
	feAudio.outcome = nil
	feAudio.mu.Unlock()

	label := "up"
	if semitones < 0 {
		label = "down"
	}
	showToast("Pitching "+ellipsizeRunes(filepath.Base(source), 40)+" "+label+"…", ToastInfo())
	go func() {
		out := feAudioPitchRun(ctx, job)
		feAudio.mu.Lock()
		feAudio.active = false
		feAudio.cancel = nil
		feAudio.outcome = &out
		feAudio.mu.Unlock()
		cancel()
	}()
	return true
}

func feAudioPitchTargetPath(source string, semitones int) (string, error) {
	dir := filepath.Dir(source)
	base := filepath.Base(source)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" {
		stem = base
	}
	label := "pitch-up"
	if semitones < 0 {
		label = "pitch-down"
	}
	return feExtractFreeName(dir, stem+"-"+label+filepath.Ext(base), false)
}

func feAudioPitchRun(ctx context.Context, job feAudioJob) (out feAudioOutcome) {
	out.Job = job
	ffmpeg, ok := checkToolPresence("ffmpeg")
	if !ok {
		out.Err = errors.New("ffmpeg is not installed")
		return out
	}
	tmp, err := os.CreateTemp(filepath.Dir(job.Target), feAudioTempPattern)
	if err != nil {
		out.Err = err
		return out
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		out.Err = err
		return out
	}
	defer os.Remove(tmpPath)

	factor := math.Pow(2, float64(job.Pitch)/12.0)
	filter := fmt.Sprintf("rubberband=pitch=%f", factor)
	args := []string{"-nostdin", "-v", "error", "-y", "-i", job.Source, "-vn", "-af", filter, "-map_metadata", "0"}
	switch job.Format {
	case feAudioMP3:
		args = append(args, "-c:a", "libmp3lame", "-q:a", "2", "-f", "mp3")
	case feAudioWAV:
		args = append(args, "-c:a", "pcm_s16le", "-f", "wav")
	default:
		out.Err = fmt.Errorf("unsupported format %q", job.Format)
		return out
	}
	args = append(args, tmpPath)
	cmd := P().CommandContext(ctx, ffmpeg, args...)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		out.Err = ctx.Err()
		return out
	}
	if err != nil {
		out.Err = errors.New(feAudioFFmpegError(output, err))
		return out
	}
	info, err := os.Stat(tmpPath)
	if err != nil {
		out.Err = err
		return out
	}
	if info.Size() == 0 {
		out.Err = errors.New("ffmpeg made an empty file")
		return out
	}
	if err := feRenameNoReplace(tmpPath, job.Target); err != nil {
		if errors.Is(err, os.ErrExist) {
			out.Err = errors.New("the output name was taken while it converted")
		} else {
			out.Err = err
		}
		return out
	}
	return out
}

// --- Job state -----------------------------------------------------------------

type feAudioJob struct {
	Source string
	Target string
	Format feAudioFormat
	Pitch  int // semitones to shift; 0 leaves the pitch alone
}

type feAudioOutcome struct {
	Job feAudioJob
	Err error
}

type feAudioState struct {
	mu      sync.Mutex
	active  bool
	job     feAudioJob
	cancel  context.CancelFunc
	outcome *feAudioOutcome
}

var feAudio = &feAudioState{}

func feAudioConvertBusy() bool {
	feAudio.mu.Lock()
	defer feAudio.mu.Unlock()
	// A finished job waits one frame for its toast and relist. Keep the rows
	// disabled until then, so starting another conversion cannot overwrite
	// that outcome before the SDL thread reports it.
	return feAudio.active || feAudio.outcome != nil
}

func feAudioConvertSnapshot() (active bool, job feAudioJob) {
	feAudio.mu.Lock()
	defer feAudio.mu.Unlock()
	return feAudio.active, feAudio.job
}

func feAudioConvertCancel() bool {
	feAudio.mu.Lock()
	cancel := feAudio.cancel
	feAudio.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

// feAudioConvertStart checks the file and ffmpeg, picks a free output name and
// starts one background job. The caller has already closed the sheet.
func feAudioConvertStart(source string, format feAudioFormat) bool {
	if !feAudioFormatKnown(format) {
		showToast("That audio format is not supported", ToastWarn())
		return false
	}
	if _, ok := feAudioSourceFormat(source); !ok {
		showToast("Convert one .wav or .mp3 file at a time", ToastInfo())
		return false
	}
	info, err := os.Stat(source)
	if err != nil || !info.Mode().IsRegular() {
		showToast("Cannot read "+filepath.Base(source), ToastError())
		return false
	}
	if feAudioConvertBusy() {
		showToast("Wait for the current conversion to finish", ToastInfo())
		return false
	}
	if _, ok := checkToolPresence("ffmpeg"); !ok {
		showToast("Audio conversion needs ffmpeg — install it in Tools", ToastWarn())
		return false
	}
	target, err := feAudioTargetPath(source, format)
	if err != nil {
		showToast("Cannot make the output name: "+err.Error(), ToastError())
		return false
	}
	job := feAudioJob{Source: source, Target: target, Format: format}
	ctx, cancel := context.WithCancel(context.Background())
	feAudio.mu.Lock()
	if feAudio.active || feAudio.outcome != nil {
		// Another press reached here while the first job was starting or
		// finishing, before its toast was reported.
		feAudio.mu.Unlock()
		cancel()
		showToast("Wait for the current conversion to finish", ToastInfo())
		return false
	}
	feAudio.active = true
	feAudio.job = job
	feAudio.cancel = cancel
	feAudio.outcome = nil
	feAudio.mu.Unlock()

	showToast("Converting "+ellipsizeRunes(filepath.Base(source), 40)+" to "+strings.ToUpper(string(format))+"…", ToastInfo())
	go func() {
		out := feAudioConvertRun(ctx, job)
		feAudio.mu.Lock()
		feAudio.active = false
		feAudio.cancel = nil
		feAudio.outcome = &out
		feAudio.mu.Unlock()
		cancel()
	}()
	return true
}

// feAudioTargetPath is the name the finished file will get. It keeps the
// source's stem and uses the extractor's free-name rule, so converting the same
// recording twice never replaces the first result.
func feAudioTargetPath(source string, format feAudioFormat) (string, error) {
	dir := filepath.Dir(source)
	base := filepath.Base(source)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" {
		stem = base
	}
	return feExtractFreeName(dir, stem+"."+string(format), false)
}

// feAudioConvertRun converts one file. It writes to a hidden temporary file in
// the destination folder and only gives it the real name once ffmpeg succeeds;
// a failure or a cancel removes the temporary file.
func feAudioConvertRun(ctx context.Context, job feAudioJob) (out feAudioOutcome) {
	out.Job = job
	if !feAudioFormatKnown(job.Format) {
		out.Err = fmt.Errorf("unsupported format %q", job.Format)
		return out
	}
	ffmpeg, ok := checkToolPresence("ffmpeg")
	if !ok {
		out.Err = errors.New("ffmpeg is not installed")
		return out
	}
	tmp, err := os.CreateTemp(filepath.Dir(job.Target), feAudioTempPattern)
	if err != nil {
		out.Err = err
		return out
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		out.Err = err
		return out
	}
	defer os.Remove(tmpPath) // still there after a failure or a cancel

	cmd := P().CommandContext(ctx, ffmpeg, feAudioConvertArgs(job.Source, job.Format, tmpPath)...)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		out.Err = ctx.Err()
		return out
	}
	if err != nil {
		out.Err = errors.New(feAudioFFmpegError(output, err))
		return out
	}
	info, err := os.Stat(tmpPath)
	if err != nil {
		out.Err = err
		return out
	}
	if info.Size() == 0 {
		out.Err = errors.New("ffmpeg made an empty file")
		return out
	}
	if err := feRenameNoReplace(tmpPath, job.Target); err != nil {
		if errors.Is(err, os.ErrExist) {
			out.Err = errors.New("the output name was taken while it converted")
		} else {
			out.Err = err
		}
		return out
	}
	return out
}

// feAudioConvertArgs builds ffmpeg's command line. The output is muted with
// -vn so album art cannot turn an audio conversion into a video mux, and -f
// names the muxer because the temporary file's extension is ".part".
func feAudioConvertArgs(source string, format feAudioFormat, output string) []string {
	args := []string{"-nostdin", "-v", "error", "-y", "-i", source, "-vn", "-map_metadata", "0"}
	switch format {
	case feAudioMP3:
		args = append(args, "-c:a", "libmp3lame", "-q:a", "2", "-f", "mp3")
	case feAudioOGG:
		args = append(args, "-c:a", "libvorbis", "-q:a", "5", "-f", "ogg")
	case feAudioWAV:
		args = append(args, "-c:a", "pcm_s16le", "-f", "wav")
	}
	return append(args, output)
}

func feAudioFormatKnown(format feAudioFormat) bool {
	switch format {
	case feAudioMP3, feAudioOGG, feAudioWAV:
		return true
	}
	return false
}

// feAudioFFmpegError keeps ffmpeg's last diagnostic line: the whole log is
// noise, and the last line is the one naming what it could not decode.
func feAudioFFmpegError(output []byte, err error) string {
	text := strings.TrimSpace(string(output))
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = strings.TrimSpace(text[i+1:])
	}
	if text == "" {
		text = err.Error()
	}
	return ellipsizeRunes(text, 180)
}

// --- Reporting back ------------------------------------------------------------

// feAudioConvertDrain reports a finished conversion on the SDL thread. The main
// loop calls it every frame, wherever the user is, so a job finished behind
// another screen still says so.
func feAudioConvertDrain(config *Config) {
	feAudio.mu.Lock()
	out := feAudio.outcome
	feAudio.outcome = nil
	feAudio.mu.Unlock()
	if out == nil {
		return
	}
	feAudioReport(config, *out)
}

// feAudioReport relists the folder when Files shows it and puts the cursor on
// the new file. The toast names the result, or why there is none.
func feAudioReport(config *Config, out feAudioOutcome) {
	if out.Err == nil && config != nil && feSceneActive(config) && !filesNav.atLocations && filesSamePath(filesNav.listedPath, filepath.Dir(out.Job.Target)) {
		focused, hasFocus := feFocusEntry(config)
		feListDirectory(config)
		if feSheet.open {
			// A sheet opened while the conversion ran acts on the row under
			// the cursor; do not move that row from under it.
			feSheet.armed = ""
			if hasFocus {
				feFocusPath(config, focused.Path)
			}
		} else {
			feFocusPath(config, out.Job.Target)
		}
	}
	msg, color := feAudioOutcomeMessage(out)
	showToast(msg, color)
}

func feAudioOutcomeMessage(out feAudioOutcome) (string, sdl.Color) {
	source := ellipsizeRunes(filepath.Base(out.Job.Source), 40)
	switch {
	case errors.Is(out.Err, context.Canceled):
		return "Stopped converting " + source + " — no file was made", ToastInfo()
	case out.Err != nil:
		return "Cannot convert " + source + ": " + out.Err.Error(), ToastError()
	}
	return "Converted " + source + " to " + strings.ToUpper(string(out.Job.Format)) + " — " + ellipsizeRunes(filepath.Base(out.Job.Target), 40), ToastSuccess()
}

// feAudioActivityItem is the activity strip's chip while a conversion runs. Its
// X stops ffmpeg; the job's own drain then removes the partial file.
func feAudioActivityItem() (activityItem, bool) {
	active, job := feAudioConvertSnapshot()
	if !active {
		return activityItem{}, false
	}
	name := ellipsizeRunes(filepath.Base(job.Source), 32)
	return activityItem{
		glyph: "♪",
		label: "Converting " + name,
		frac:  -1,
		tint:  installHighlight(),
		cancel: func() {
			if feAudioConvertCancel() {
				showToast("Stopping "+name+"…", ToastInfo())
			}
		},
	}, true
}

// fePmpActions offers an action to open a .pmp project in PenguinMod.
func fePmpActions(targets []FileEntry) []feAction {
	if len(targets) != 1 {
		return nil
	}
	target := targets[0]
	if target.IsDir || target.Name == ".." {
		return nil
	}
	if !strings.EqualFold(filepath.Ext(target.Name), ".pmp") {
		return nil
	}
	return []feAction{{Kind: feActPmpRun, Label: "Open in PenguinMod", Detail: "opens the editor in the browser", Enabled: true}}
}

// fePmpRun opens the PenguinMod editor. The reader loads the .pmp file there
// with File > Load from your computer; the browser cannot read the card's
// files on its own.
func fePmpRun(config *Config) {
	if !browserOpenURL(config, "https://studio.penguinmod.com/editor.html") {
		return
	}
	showToast("In PenguinMod, use File > Load from your computer to pick the .pmp file", ToastInfo())
}
