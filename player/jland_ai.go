package main

// jland_ai.go — Juka AI Builder: describe a building and Juka AI places it
// near the player.
//
// With a key and internet it asks the chosen provider (Groq by default); the
// model answers with a small JSON plan (kind, size and materials). Offline the
// built-in parser understands requests like "cozy wooden cabin" or "stone
// tower", and when the offline model is installed it can read freer requests.
// The plan is then built on flat ground in front of the player, through the
// normal edit path so autosave and multiplayer hosts stay in step.

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// jlandAIVKTarget aims the on-screen keyboard at the AI builder prompt.
	jlandAIVKTarget vkTargetKind = 2719
	// jlandAIMaxPromptLen bounds the prompt, in bytes.
	jlandAIMaxPromptLen = 240
	// jlandAIRequestTimeout bounds one AI request.
	jlandAIRequestTimeout = 60 * time.Second
)

// jlandAI is the builder's state. Main thread only, apart from the goroutine
// that posts its finished answer back with jlandAIPost.
var jlandAI struct {
	prompt string
	reply  string
	source string // "groq", "offline-model", "offline" or ""
	busy   bool
	seed   int64
}

// jlandAIIdea is one quick build row on the AI Builder sheet: a short row
// label and detail, and the full request sent to the builder.
type jlandAIIdea struct {
	Label  string
	Detail string
	Prompt string
}

var jlandAIQuickIdeas = [...]jlandAIIdea{
	{"Cozy cabin", "Planks, lamp, bookshelf", "Build a cozy wooden cabin with a lamp and bookshelf"},
	{"Stone tower", "Tall stone tower with a torch", "Build a tall stone tower with a torch"},
	{"Flower garden", "Fence and carpet path", "Build a flower garden with a fence and carpet path"},
	{"Sandstone pyramid", "Warm sandstone, gold top", "Build a sandstone pyramid with a golden top"},
}

// jlandAIWire is the JSON shape the provider and offline model return.
type jlandAIWire struct {
	Reply  string `json:"reply"`
	Build  string `json:"build"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Wall   string `json:"wall"`
	Roof   string `json:"roof"`
	Floor  string `json:"floor"`
	Light  string `json:"light"`
	Door   string `json:"door"`
	Decor  string `json:"decor"`
}

// jlandAIPlan is one resolved building plan, still using block names until the
// builder turns them into tiles.
type jlandAIPlan struct {
	Reply  string
	Build  string
	Width  int
	Height int
	Wall   string
	Roof   string
	Floor  string
	Light  string
	Door   string
	Decor  string
}

// jlandAIResult is one finished answer from the local parser or a model.
type jlandAIResult struct {
	plan   jlandAIPlan
	apply  bool
	note   string
	source string
}

// ── Prompt and keyboard ──────────────────────────────────────────────────

// jlandAITrimPrompt folds line breaks to spaces and bounds the result.
func jlandAITrimPrompt(text string) string {
	text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(text)
	return vkTruncateUTF8(text, jlandAIMaxPromptLen)
}

// vkOpenJLandAI opens the keyboard on the AI builder prompt.
func vkOpenJLandAI() {
	chatInputActive = false
	unitInputActive = false
	vkTarget = jlandAIVKTarget
	vkLayer = vkLayerLetters
	vkLayoutSig = ""
	keyboardPosY, keyboardPosX = 0, 0
	vkTextSelected = strings.TrimSpace(jlandAI.prompt) != ""
	virtualKeyboardActive = true
	vkAnimStart = sdl.GetTicks64()
	sdl.StartTextInput()
	vkEnsureLayout()
}

// jlandAIInputSubmit receives the prompt from the keyboard.
func jlandAIInputSubmit(text string) {
	text = strings.TrimSpace(jlandAITrimPrompt(text))
	if text == "" {
		ShowToast("Describe what to build", ToastKindInfo)
		return
	}
	jlandAIStart(text)
}

// jlandAIStatusLabel names where answers come from right now.
func jlandAIStatusLabel() string {
	if jlandAI.busy {
		return "Juka AI is designing your build…"
	}
	switch jlandAI.source {
	case "groq":
		name := strings.TrimSpace(aiProviderName())
		if name == "" {
			name = "Groq"
		}
		return name + " · online"
	case "offline-model":
		return "Offline model"
	case "offline":
		return "Built-in builder"
	}
	if key := strings.TrimSpace(aiKeyNow()); key != "" && IsOnline() && !netReconnecting() {
		name := strings.TrimSpace(aiProviderName())
		if name == "" {
			name = "Groq"
		}
		return name + " · online"
	}
	if offlineAIReady() {
		return "Offline model"
	}
	return "Built-in builder"
}

// jlandAIHelpText is what Juka AI says when it could not understand.
func jlandAIHelpText() string {
	return "Tell me what to build, such as \"cozy wooden cabin\", \"stone tower\", " +
		"\"flower garden\", or \"sandstone pyramid\". I work offline; add an AI key " +
		"in Settings → General for freer requests."
}

// jlandAISheetRows builds the AI Builder sheet's rows from live state.
func jlandAISheetRows() []jlandSheetRow {
	prompt := strings.TrimSpace(jlandAI.prompt)
	promptDetail := "Tap to type what to build"
	if prompt != "" {
		promptDetail = prompt
	}
	rows := []jlandSheetRow{
		{label: "Ask", detail: promptDetail, action: jlandActAIPrompt},
		{label: "Build it", detail: jlandAIStatusLabel(), action: jlandActAIBuild},
	}
	for _, idea := range jlandAIQuickIdeas {
		rows = append(rows, jlandSheetRow{
			label:  idea.Label,
			detail: idea.Detail,
			action: jlandActAIQuick,
			invite: idea.Prompt,
		})
	}
	if reply := strings.TrimSpace(jlandAI.reply); reply != "" {
		rows = append(rows, jlandSheetRow{label: "Juka AI", detail: reply, action: jlandActNone})
	}
	rows = append(rows, jlandSheetRow{label: "Close", action: jlandActClose})
	return rows
}

// jlandOpenAISheet opens the AI Builder from the Tools sheet.
func jlandOpenAISheet() {
	if virtualKeyboardActive {
		return
	}
	if jlandNet.client != nil {
		ShowToast("Leave the session to use AI Builder", ToastKindInfo)
		return
	}
	jlandUI.sheet = jlandSheetAI
	jlandUI.resumePause = false
	jlandUI.focus = 0
	jlandUI.rows = nil
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	jlandSheetRefresh(sdl.GetTicks64())
	PlayActivateSound()
}

// jlandAISubmitPrompt starts a build from the prompt already typed.
func jlandAISubmitPrompt() {
	if jlandAI.busy {
		ShowToast("Juka AI is still building", ToastKindInfo)
		return
	}
	text := strings.TrimSpace(jlandAI.prompt)
	if text == "" {
		vkOpenJLandAI()
		return
	}
	jlandAIStart(text)
}

// jlandAIStart asks Juka AI to design and build the request.
func jlandAIStart(request string) {
	request = strings.TrimSpace(jlandAITrimPrompt(request))
	if request == "" {
		vkOpenJLandAI()
		return
	}
	if jlandAI.busy {
		ShowToast("Juka AI is still building", ToastKindInfo)
		return
	}
	if jlandNet.client != nil {
		ShowToast("Leave the session to use AI Builder", ToastKindInfo)
		return
	}
	jlandAI.prompt = request
	jlandAI.reply = ""
	jlandAI.busy = true
	jlandAI.source = ""
	jlandAI.seed = 0
	if g := jlandRT.game; g != nil {
		jlandAI.seed = g.Seed
	}
	jlandUI.rowsAt = 0
	jlandUI.rowSig = ""
	if jlandUI.sheet == jlandSheetAI {
		jlandSheetRefresh(sdl.GetTicks64())
	}
	ShowToast("Juka AI is designing your build…", ToastKindInfo)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), jlandAIRequestTimeout)
		defer cancel()
		res := jlandAICompose(ctx, request)
		jlandAIPost(func() { jlandAIFinish(res) })
	}()
}

// ── Parsing and model prompts ────────────────────────────────────────────

func jlandAIContainsAny(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func jlandClampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// jlandAINormalizeKind maps a build name from a request or a model onto the
// kinds the builder knows.
func jlandAINormalizeKind(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case jlandAIContainsAny(s, "tower", "castle", "lighthouse", "fortress", "battlement"):
		return "tower"
	case jlandAIContainsAny(s, "pyramid", "ziggurat"):
		return "pyramid"
	case jlandAIContainsAny(s, "garden", "orchard", "flower bed", "park", "farm"):
		return "garden"
	case jlandAIContainsAny(s, "shrine", "temple", "altar", "monument", "statue"):
		return "shrine"
	case jlandAIContainsAny(s, "wall", "rampart", "gate"):
		return "wall"
	case jlandAIContainsAny(s, "cabin", "house", "home", "cottage", "hut", "shack", "shelter", "base"):
		return "cabin"
	}
	return ""
}

// jlandAIParseJSON reads the model's JSON plan. Unknown or missing build kinds
// are refused so the caller can fall back to the local parser.
func jlandAIParseJSON(raw string) (jlandAIPlan, bool) {
	i := strings.Index(raw, "{")
	j := strings.LastIndex(raw, "}")
	if i < 0 || j <= i {
		return jlandAIPlan{}, false
	}
	var w jlandAIWire
	if err := json.Unmarshal([]byte(raw[i:j+1]), &w); err != nil {
		return jlandAIPlan{}, false
	}
	kind := jlandAINormalizeKind(w.Build)
	if kind == "" {
		return jlandAIPlan{}, false
	}
	return jlandAIPlan{
		Reply:  strings.TrimSpace(w.Reply),
		Build:  kind,
		Width:  w.Width,
		Height: w.Height,
		Wall:   w.Wall,
		Roof:   w.Roof,
		Floor:  w.Floor,
		Light:  w.Light,
		Door:   w.Door,
		Decor:  w.Decor,
	}, true
}

// jlandAIParseLocal understands common requests without a model.
func jlandAIParseLocal(text string) (jlandAIPlan, bool) {
	l := strings.ToLower(text)
	kind := jlandAINormalizeKind(l)
	if kind == "" {
		return jlandAIPlan{}, false
	}
	p := jlandAIPlan{Build: kind}
	switch {
	case jlandAIContainsAny(l, "dungeon", "dark", "black"):
		p.Wall, p.Roof = "Dungeon Brick", "Stone Bricks"
	case jlandAIContainsAny(l, "sand", "desert", "egypt"):
		p.Wall = "Sandstone"
	case jlandAIContainsAny(l, "snow", "ice", "frozen", "winter"):
		p.Wall = "Snow"
		if kind == "cabin" || kind == "tower" {
			p.Roof = "Ice"
		}
	case jlandAIContainsAny(l, "brick", "red"):
		p.Wall, p.Roof = "Brick", "Brick"
	case jlandAIContainsAny(l, "glass", "greenhouse"):
		p.Wall, p.Roof = "Glass", "Glass"
	case jlandAIContainsAny(l, "stone", "rock", "cobble"):
		p.Wall, p.Roof = "Cobblestone", "Stone Bricks"
	case jlandAIContainsAny(l, "wood", "wooden", "oak", "timber", "cozy"):
		p.Wall, p.Roof = "Planks", "Brick"
	}
	if jlandAIContainsAny(l, "gold", "golden") {
		p.Roof = "Gold"
	}
	if jlandAIContainsAny(l, "diamond") {
		p.Decor = "Diamond"
	}
	if jlandAIContainsAny(l, "torch", "fire") {
		p.Light = "Torch"
	}
	if jlandAIContainsAny(l, "lamp", "lantern") {
		p.Light = "Lamp"
	}
	if jlandAIContainsAny(l, "book", "library") {
		p.Decor = "Bookshelf"
	}
	if jlandAIContainsAny(l, "crate", "barrel", "storage") {
		p.Decor = "Crate"
	}
	if jlandAIContainsAny(l, "flower", "rose", "garden") {
		p.Decor = "Flower"
	}
	if jlandAIContainsAny(l, "carpet", "rug") {
		p.Floor = "Carpet"
	}
	if jlandAIContainsAny(l, "small", "tiny", "little", "mini", "short") {
		switch kind {
		case "cabin":
			p.Width, p.Height = 7, 5
		case "tower":
			p.Width, p.Height = 5, 8
		case "pyramid", "garden", "shrine", "wall":
			p.Width = 7
		}
	}
	if jlandAIContainsAny(l, "big", "large", "huge", "great", "grand") {
		switch kind {
		case "cabin":
			p.Width, p.Height = 11, 7
		case "tower":
			p.Width, p.Height = 7, 12
		case "pyramid", "garden", "shrine":
			p.Width = 11
		case "wall":
			p.Width = 13
		}
	}
	if jlandAIContainsAny(l, "tall", "high") {
		switch kind {
		case "cabin":
			p.Height = 7
		case "tower":
			p.Height = 12
		}
	}
	p.Reply = "Built a " + kind + " near you."
	return p, true
}

// jlandAIResolvePlan fills defaults and clamps sizes for the chosen kind.
func jlandAIResolvePlan(p jlandAIPlan) jlandAIPlan {
	p.Build = jlandAINormalizeKind(p.Build)
	if p.Build == "" {
		p.Build = "cabin"
	}
	switch p.Build {
	case "tower":
		if p.Width == 0 {
			p.Width = 7
		}
		if p.Height == 0 {
			p.Height = 10
		}
		p.Width = jlandClampInt(p.Width, 5, 7)
		p.Height = jlandClampInt(p.Height, 7, 12)
		if p.Wall == "" {
			p.Wall = "Stone Bricks"
		}
		if p.Roof == "" {
			p.Roof = "Stone Bricks"
		}
		if p.Door == "" {
			p.Door = "Wood Door"
		}
		if p.Light == "" {
			p.Light = "Lamp"
		}
		if p.Decor == "" {
			p.Decor = "Glass"
		}
	case "shrine":
		if p.Width == 0 {
			p.Width = 9
		}
		p.Width = jlandClampInt(p.Width, 7, 11)
		p.Height = 5
		if p.Wall == "" {
			p.Wall = "Pillar"
		}
		if p.Roof == "" {
			p.Roof = "Stone Bricks"
		}
		if p.Floor == "" {
			p.Floor = "Carpet"
		}
		if p.Light == "" {
			p.Light = "Torch"
		}
		if p.Decor == "" {
			p.Decor = "Flower"
		}
	case "garden":
		if p.Width == 0 {
			p.Width = 9
		}
		p.Width = jlandClampInt(p.Width, 7, 11)
		p.Height = 2
		if p.Wall == "" {
			p.Wall = "Fence"
		}
		if p.Roof == "" {
			p.Roof = "Fence"
		}
		if p.Floor == "" {
			p.Floor = "Carpet"
		}
		if p.Decor == "" {
			p.Decor = "Flower"
		}
	case "pyramid":
		if p.Width == 0 {
			p.Width = 9
		}
		p.Width = jlandClampInt(p.Width, 7, 11)
		if p.Width%2 == 0 {
			p.Width++
		}
		p.Height = (p.Width + 1) / 2
		if p.Wall == "" {
			p.Wall = "Sandstone"
		}
		if p.Roof == "" {
			p.Roof = "Gold"
		}
		if p.Door == "" {
			p.Door = "Wood Door"
		}
		if p.Light == "" {
			p.Light = "Torch"
		}
	case "wall":
		if p.Width == 0 {
			p.Width = 11
		}
		p.Width = jlandClampInt(p.Width, 7, 13)
		p.Height = 4
		if p.Wall == "" {
			p.Wall = "Stone Bricks"
		}
		if p.Roof == "" {
			p.Roof = "Stone Bricks"
		}
		if p.Door == "" {
			p.Door = "Wood Door"
		}
	default:
		p.Build = "cabin"
		if p.Width == 0 {
			p.Width = 9
		}
		if p.Height == 0 {
			p.Height = 6
		}
		p.Width = jlandClampInt(p.Width, 7, 11)
		p.Height = jlandClampInt(p.Height, 5, 8)
		if p.Wall == "" {
			p.Wall = "Planks"
		}
		if p.Roof == "" {
			p.Roof = "Brick"
		}
		if p.Floor == "" {
			p.Floor = "Carpet"
		}
		if p.Light == "" {
			p.Light = "Lamp"
		}
		if p.Door == "" {
			p.Door = "Wood Door"
		}
		if p.Decor == "" {
			p.Decor = "Bookshelf"
		}
	}
	return p
}

// jlandAIMaterialList lists block names the model may choose for materials.
func jlandAIMaterialList() string {
	var names []string
	for t := jlandAir + 1; t < jlandTileCount; t++ {
		if t == jlandTNT || t == jlandChest || t == jlandWater || t == jlandBedrock {
			continue
		}
		if !jlandValidBlock(t) {
			continue
		}
		names = append(names, jlandDef(t).Name)
	}
	return strings.Join(names, ", ")
}

func jlandAISystemPrompt() string {
	var b strings.Builder
	b.WriteString("You design small builds for JukaLand, a 2D block-building game. ")
	b.WriteString("Answer with ONE JSON object only, no markdown, as compact as you can: ")
	b.WriteString(`{"reply":"one short sentence","build":"cabin","width":9,"height":6,"wall":"Planks","roof":"Brick","floor":"Carpet","light":"Lamp","door":"Wood Door","decor":"Bookshelf"}. `)
	b.WriteString("build is one of: cabin, tower, shrine, garden, pyramid, wall. ")
	b.WriteString("width and height are whole numbers; leave out values you do not want to change. ")
	b.WriteString("Choose wall, roof, floor, light, door and decor from these block names: ")
	b.WriteString(jlandAIMaterialList())
	b.WriteString(". Pick materials that fit the request: a red roof is Brick, a stone tower is Stone Bricks, ")
	b.WriteString("a desert pyramid is Sandstone, a garden uses Fence and Flower. Keep it small and safe: never use TNT. ")
	b.WriteString("Keep reply to one friendly sentence.")
	return b.String()
}

func jlandAIOfflinePrompt(question string) string {
	const system = "You design builds for a 2D block game. Answer with one JSON object only: " +
		`{"reply":"one short sentence","build":"cabin","wall":"Planks","roof":"Brick","light":"Lamp","decor":"Bookshelf"}. ` +
		"build is cabin, tower, shrine, garden, pyramid or wall. " +
		"Materials: Planks, Brick, Stone Bricks, Cobblestone, Sandstone, Glass, Fence, Pillar, Wood Door, Lamp, Torch, Bookshelf, Carpet, Flower, Gold."
	return offlineAIChatPrompt(system, question)
}

// jlandAICompose answers request: the provider when online with a key, the
// built-in parser or offline model otherwise.
func jlandAICompose(ctx context.Context, request string) jlandAIResult {
	request = strings.TrimSpace(request)
	if request == "" {
		return jlandAIResult{note: jlandAIHelpText(), source: "offline"}
	}
	if key := strings.TrimSpace(aiKeyNow()); key != "" && IsOnline() && !netReconnecting() {
		messages := []map[string]string{
			{"role": "system", "content": jlandAISystemPrompt()},
			{"role": "user", "content": request},
		}
		raw, err := chatGroqAskCtx(ctx, key, aiModelsNow(), messages, nil)
		if err == nil {
			raw = chatStripThink(raw)
			if plan, ok := jlandAIParseJSON(raw); ok {
				return jlandAIResult{plan: plan, apply: true, note: plan.Reply, source: "groq"}
			}
			if plan, ok := jlandAIParseLocal(request); ok {
				return jlandAIResult{plan: plan, apply: true, note: plan.Reply, source: "groq"}
			}
			if text := strings.TrimSpace(raw); text != "" {
				return jlandAIResult{note: text, source: "groq"}
			}
		} else {
			logWarn("jlandai", "provider request failed: %v", err)
		}
	}
	if plan, ok := jlandAIParseLocal(request); ok {
		return jlandAIResult{plan: plan, apply: true, note: plan.Reply, source: "offline"}
	}
	if offlineAIReady() {
		raw, err := offlineAIAnswerPrompt(ctx, jlandAIOfflinePrompt(request), nil)
		if err == nil {
			raw = strings.TrimSpace(raw)
			if plan, ok := jlandAIParseJSON(raw); ok {
				return jlandAIResult{plan: plan, apply: true, note: plan.Reply, source: "offline-model"}
			}
			if plan, ok := jlandAIParseLocal(raw); ok {
				return jlandAIResult{plan: plan, apply: true, note: plan.Reply, source: "offline-model"}
			}
			if raw != "" {
				return jlandAIResult{note: raw, source: "offline-model"}
			}
		} else {
			logWarn("jlandai", "offline model request failed: %v", err)
		}
	}
	return jlandAIResult{note: jlandAIHelpText(), source: "offline"}
}

// ── Main-thread queue ────────────────────────────────────────────────────

var jlandAIQueue struct {
	mu   sync.Mutex
	jobs []func()
}

// jlandAIPost queues work for the main loop (jlandAIDrainUI drains it).
func jlandAIPost(fn func()) {
	if fn == nil {
		return
	}
	jlandAIQueue.mu.Lock()
	jlandAIQueue.jobs = append(jlandAIQueue.jobs, fn)
	jlandAIQueue.mu.Unlock()
}

// jlandAIDrainUI runs the queued main-loop work.
func jlandAIDrainUI() {
	for {
		jlandAIQueue.mu.Lock()
		if len(jlandAIQueue.jobs) == 0 {
			jlandAIQueue.mu.Unlock()
			return
		}
		fn := jlandAIQueue.jobs[0]
		jlandAIQueue.jobs = jlandAIQueue.jobs[1:]
		jlandAIQueue.mu.Unlock()
		fn()
	}
}

// jlandAIFinish applies an answer and shows the reply. Main thread only.
func jlandAIFinish(res jlandAIResult) {
	jlandAI.busy = false
	if res.source != "" {
		jlandAI.source = res.source
	}
	g := jlandRT.game
	if res.apply {
		switch {
		case jlandNet.client != nil:
			res.note = "Leave the session to use AI Builder"
		case g == nil || g.World == nil:
			res.note = "No world is open to build in"
		case g.Seed != jlandAI.seed:
			res.note = "The world changed while I was designing — ask again"
		default:
			say, ok := jlandAIBuildPlanNow(g, res.plan)
			if ok {
				if strings.TrimSpace(res.note) == "" {
					res.note = say
				}
				ShowToast("Juka AI built it near you", ToastKindSuccess)
			} else {
				res.note = say
				ShowToast(say, ToastKindWarning)
			}
		}
	}
	if strings.TrimSpace(res.note) == "" {
		res.note = jlandAIHelpText()
	}
	jlandAI.reply = res.note
	jlandUI.rowsAt = 0
	jlandUI.rowSig = ""
	if jlandUI.sheet == jlandSheetAI {
		jlandSheetRefresh(sdl.GetTicks64())
	}
}

// ── Building the plan ────────────────────────────────────────────────────

// jlandAITile turns a block name into a placeable tile, skipping unsafe blocks.
func jlandAITile(name string, fallback jlandTile) jlandTile {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return fallback
	}
	for t := jlandAir + 1; t < jlandTileCount; t++ {
		if t == jlandTNT || t == jlandChest || t == jlandWater || t == jlandBedrock {
			continue
		}
		if !jlandValidBlock(t) {
			continue
		}
		if strings.ToLower(jlandDef(t).Name) == name {
			return t
		}
	}
	switch name {
	case "wood", "wooden", "timber", "oak":
		return jlandPlanks
	case "cobble", "rock":
		return jlandCobble
	case "stone brick", "stone bricks":
		return jlandStoneBrick
	case "red":
		return jlandBrick
	case "door":
		return jlandDoor
	case "window", "glass window":
		return jlandGlass
	case "golden":
		return jlandGold
	}
	return fallback
}

// jlandAISite finds a flat, dry, natural patch of ground near the player, with
// room for a build of the given width and height. It returns the left column
// and the ground row (the solid row the build stands on).
func jlandAISite(g *jlandGame, width, maxH int) (x0, baseY int, ok bool) {
	if g == nil || g.World == nil || width <= 0 || maxH <= 0 {
		return 0, 0, false
	}
	w := g.World
	px := int(math.Floor(g.P.X))
	py := int(math.Floor(g.P.Y))
	if px < 0 {
		px = 0
	}
	if px >= w.W {
		px = w.W - 1
	}
	// Building only makes sense on or near the surface, not deep in a cave.
	if py > w.Surface[px]+6 {
		return 0, 0, false
	}
	dirs := [2]int{1, -1}
	if g.P.Facing < 0 {
		dirs = [2]int{-1, 1}
	}
	for d := 3; d <= 18; d++ {
		for _, dir := range dirs {
			cx := px + dir*d
			x0 = cx - width/2
			if x0 < 2 || x0+width > w.W-2 {
				continue
			}
			// Never build on top of the player's own column.
			if x0 <= px+1 && x0+width-1 >= px-1 {
				continue
			}
			baseY = 0
			for x := x0; x < x0+width; x++ {
				if w.Surface[x] > baseY {
					baseY = w.Surface[x]
				}
			}
			if baseY < maxH+4 || baseY > w.H-6 {
				continue
			}
			good := true
			for x := x0; x < x0+width && good; x++ {
				sd := w.Surface[x]
				// Flat within one tile: the pad levels the higher side.
				if sd < baseY-1 || sd > baseY {
					good = false
					break
				}
				switch w.at(x, sd) {
				case jlandGrass, jlandDirt, jlandSand, jlandSnow, jlandStone, jlandSandstone, jlandGravel:
				default:
					good = false
					break
				}
				if !good {
					break
				}
				for y := baseY - maxH; y < baseY; y++ {
					if y < 0 {
						good = false
						break
					}
					t := w.at(x, y)
					switch t {
					case jlandAir, jlandFlower, jlandCactus, jlandTrunk, jlandLeaves, jlandCloud:
						continue
					case jlandWater, jlandIce, jlandChest, jlandBedrock:
						good = false
					default:
						// A ground bump at the pad edge is leveled; any other
						// solid block is likely something the player built.
						if y >= sd {
							continue
						}
						good = false
					}
					if !good {
						break
					}
				}
			}
			if good {
				return x0, baseY, true
			}
		}
	}
	return 0, 0, false
}

type jlandAIBuilder struct {
	g *jlandGame
	w *jlandWorld
}

// set writes one cell through the normal edit path: count, undo history,
// cloud save and session sync.
func (b *jlandAIBuilder) set(x, y int, t jlandTile) {
	if b == nil || b.g == nil || b.w == nil || !b.w.in(x, y) {
		return
	}
	old := b.w.at(x, y)
	if old == t {
		return
	}
	if t == jlandAir && old != jlandAir && !jlandDef(old).Replace {
		b.g.Stats.Mined++
		if old == jlandChest {
			b.g.Stats.Treasure++
		}
	}
	if t != jlandAir && t != jlandWater && jlandDef(old).Replace {
		b.g.Stats.Placed++
	}
	b.w.set(x, y, t)
	b.g.recordChange(x, y, old, t)
	jlandSupabaseSaveTile(b.g.Seed, x, y, t)
	jlandNetLocalEdit(x, y, t)
	b.g.dirty = true
}

func jlandAIIdleTile(t jlandTile) bool {
	return t == jlandAir || !jlandDef(t).Solid
}

// jlandAIBuildPlanNow builds the plan near the player. Main thread only. It
// returns a reply and whether anything was built.
func jlandAIBuildPlanNow(g *jlandGame, plan jlandAIPlan) (string, bool) {
	if g == nil || g.World == nil {
		return "No world is open to build in", false
	}
	plan = jlandAIResolvePlan(plan)
	w := g.World
	width := plan.Width
	maxH := 8
	switch plan.Build {
	case "cabin":
		maxH = plan.Height + 3
	case "tower":
		maxH = plan.Height + 2
	case "shrine":
		maxH = 7
	case "garden":
		maxH = 2
	case "pyramid":
		maxH = (width+1)/2 + 1
	case "wall":
		maxH = 4
	}
	x0, baseY, ok := jlandAISite(g, width, maxH)
	if !ok {
		return "I need flat dry ground near you to build on — stand on the surface with room in front.", false
	}

	wall := jlandAITile(plan.Wall, jlandPlanks)
	roof := jlandAITile(plan.Roof, jlandBrick)
	floorT := jlandAITile(plan.Floor, jlandAir)
	light := jlandAITile(plan.Light, jlandAir)
	door := jlandAITile(plan.Door, jlandDoor)
	decor := jlandAITile(plan.Decor, jlandBookshelf)
	b := &jlandAIBuilder{g: g, w: w}

	// Clear the build volume: plants, trunks and a one-tile ground bump go,
	// and the rest is left as sky for the structure.
	for y := baseY - maxH; y < baseY; y++ {
		for x := x0; x < x0+width; x++ {
			b.set(x, y, jlandAir)
		}
	}

	switch plan.Build {
	case "tower":
		W, H := plan.Width, plan.Height
		for y := baseY - H; y < baseY; y++ {
			b.set(x0, y, wall)
			b.set(x0+W-1, y, wall)
		}
		// The door faces the side the player stands on.
		doorX, decorX := x0+W-1, x0
		if g.P.X < float64(x0) {
			doorX, decorX = x0, x0+W-1
		}
		b.set(doorX, baseY-1, door)
		b.set(doorX, baseY-2, door)
		for x := x0; x < x0+W; x++ {
			b.set(x, baseY-H-1, roof)
		}
		for i := 0; i < W; i += 2 {
			b.set(x0+i, baseY-H-2, roof)
		}
		if decor != jlandAir && decor != door {
			mid := baseY - H/2 - 1
			b.set(decorX, mid, decor)
		}
		if light != jlandAir {
			b.set(x0+W/2, baseY-H, light)
		}
	case "shrine":
		W := plan.Width
		for y := baseY - 4; y < baseY; y++ {
			b.set(x0+1, y, wall)
			b.set(x0+W-2, y, wall)
		}
		for x := x0; x < x0+W; x++ {
			b.set(x, baseY-5, roof)
		}
		for x := x0 + 2; x <= x0+W-3; x++ {
			b.set(x, baseY-6, roof)
		}
		if jog := jlandAIIdleTile(floorT); floorT != jlandAir && jog {
			for x := x0 + 3; x <= x0+W-4; x++ {
				b.set(x, baseY-1, floorT)
			}
		}
		if decor != jlandAir {
			b.set(x0+2, baseY-1, decor)
			b.set(x0+W-3, baseY-1, decor)
		}
		if light != jlandAir {
			b.set(x0+W/2, baseY-4, light)
		}
	case "garden":
		W := plan.Width
		gap := x0 + W/2 - 1
		for x := x0; x < x0+W; x++ {
			if x == gap || x == gap+1 {
				if floorT != jlandAir && jlandAIIdleTile(floorT) {
					b.set(x, baseY-1, floorT)
				}
				continue
			}
			b.set(x, baseY-1, wall)
		}
		if decor != jlandAir {
			for x := x0 + 2; x <= x0+W-3; x += 2 {
				b.set(x, baseY-2, decor)
			}
		}
		if light != jlandAir {
			b.set(x0, baseY-2, light)
		}
	case "pyramid":
		W := plan.Width
		steps := (W + 1) / 2
		for i := 0; i < steps; i++ {
			y := baseY - 1 - i
			for x := x0 + i; x <= x0+W-1-i; x++ {
				b.set(x, y, wall)
			}
		}
		b.set(x0+W/2, baseY-steps, roof)
		if door != jlandAir {
			b.set(x0+W/2, baseY-1, door)
			b.set(x0+W/2, baseY-2, door)
		}
		if light != jlandAir {
			b.set(x0+W/2, baseY-3, light)
		}
	case "wall":
		W := plan.Width
		for x := x0; x < x0+W; x++ {
			for y := baseY - 3; y < baseY; y++ {
				b.set(x, y, wall)
			}
			if (x-x0)%2 == 0 {
				b.set(x, baseY-4, roof)
			}
		}
		if door != jlandAir {
			b.set(x0+W/2, baseY-1, door)
			b.set(x0+W/2, baseY-2, door)
		}
		if light != jlandAir {
			b.set(x0+W/2, baseY-4, light)
		}
	default: // cabin
		W, H := plan.Width, plan.Height
		for y := baseY - H; y < baseY; y++ {
			b.set(x0, y, wall)
			b.set(x0+W-1, y, wall)
		}
		// The door faces the side the player stands on, and the decor sits
		// just inside the wall opposite it.
		doorX, decorX := x0+W-1, x0+1
		if g.P.X < float64(x0) {
			doorX, decorX = x0, x0+W-2
		}
		b.set(doorX, baseY-1, door)
		b.set(doorX, baseY-2, door)
		roofLayers := 2
		if W >= 9 {
			roofLayers = 3
		}
		if H+roofLayers > maxH {
			roofLayers = maxH - H
			if roofLayers < 1 {
				roofLayers = 1
			}
		}
		for k := 0; k < roofLayers; k++ {
			y := baseY - H - 1 - k
			for x := x0 + k; x <= x0+W-1-k; x++ {
				b.set(x, y, roof)
			}
		}
		if floorT != jlandAir && jlandAIIdleTile(floorT) {
			for x := x0 + 2; x <= x0+W-3; x++ {
				b.set(x, baseY-1, floorT)
			}
		}
		if decor != jlandAir {
			b.set(decorX, baseY-1, decor)
		}
		if light != jlandAir {
			b.set(x0+W/2, baseY-H, light)
		}
	}

	return "Built a " + plan.Build + " near you.", true
}
