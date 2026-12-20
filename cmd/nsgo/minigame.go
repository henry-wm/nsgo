package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	buildtargets "github.com/nsgo-dev/nsgo/targets"
)

// The minigame_<platform> targets write a mini game project for WeChat or Douyin: game.js and the runtime (minigame/, embedded here, beside the mini programs' shared nsgo/ files), the app's module brotli compressed in a subpackage of its own, as WXWebAssembly and TTWebAssembly load only files of the code package, and the files the developer tool reads. A mini game has no pages and no render layer: the module paints every view onto the game's screen canvas (internal/platform/miniprogram, tagged nsgominigame).

//go:embed minigame
var minigameRuntime embed.FS

// miniGamePlatform is a platform mini games run on: its package limits and the developer tool that opens them.
type miniGamePlatform struct {
	// name follows minigame_ in the target's name and names the platform in nsgo.yaml's minigame.appid and the runtime's config.js; title in messages.
	name, title string
	// project is the file its tool reads the project from, tourist the AppID it previews a project without one of its own with.
	project, tourist string
	// tool is its developer tool on macOS, download where to get it.
	tool, download string
	// subpackagesKey is the key game.json declares subpackages under.
	subpackagesKey string
}

// WeChat declares subpackages under game.json's subpackages and Douyin under subPackages in camel case (see targets.MiniGameLimits for their size limits).
var miniGamePlatforms = []miniGamePlatform{
	{name: "wechat", title: "WeChat", project: "project.config.json", tourist: "touristappid",
		tool: "/Applications/wechatwebdevtools.app", download: "https://developers.weixin.qq.com/minigame/dev/devtools/download.html",
		subpackagesKey: "subpackages"},
	{name: "douyin", title: "Douyin", project: "project.config.json",
		tool: "/Applications/抖音开发者工具.app", download: "https://developer.open-douyin.com/docs/resource/zh-CN/mini-game/develop/guide/dev-tools/developer-instrument-update-and-download",
		subpackagesKey: "subPackages"},
}

func (mg miniGamePlatform) limits() buildtargets.MiniGamePackageLimits {
	limits, _ := buildtargets.MiniGameLimits(mg.name)
	return limits
}

// miniGameTargets are the mini game targets' names.
func miniGameTargets() []string {
	out := make([]string, len(miniGamePlatforms))
	for i, mg := range miniGamePlatforms {
		out[i] = "minigame_" + mg.name
	}
	return out
}

// miniGamePlatformOf returns the platform of a mini game target.
func miniGamePlatformOf(target string) (miniGamePlatform, bool) {
	name, ok := strings.CutPrefix(target, "minigame_")
	for _, mg := range miniGamePlatforms {
		if ok && mg.name == name {
			return mg, true
		}
	}
	return miniGamePlatform{}, false
}

// minigameTags are a mini game's tags: the mini program backend, its mini game variant, which paints on the screen canvas, and no shader compiler, which an app that draws no shader leaves out for its package's size.
var minigameTags = []string{"nsgominiprogram", "nsgominigame", "nsgo_noshader"}

// minigameGPUTags are the tags of a mini game that draws with shaders (shaderUse): the compilers stay in, and the screen draws through WebGL 2 (internal/platform/miniprogram/minigame_gl.go).
var minigameGPUTags = []string{"nsgominiprogram", "nsgominigame"}

// miniProgramPlatform is the mini program platform whose developer tool opens mg's projects too.
func (mg miniGamePlatform) miniProgramPlatform() miniProgramPlatform {
	mp, _ := miniProgramPlatformOf("miniprogram_" + mg.name)
	return mp
}

// buildMiniGame writes the project to dir, as buildMiniProgram does a mini program's: the module with encoding/json's first implementation, again without inlining when the packages pass the platform's limits, which fail the build.
func buildMiniGame(ctx context.Context, p *project, mg miniGamePlatform, dir string) error {
	if p.Release && p.devClient {
		p.devClient = false
		defer func() { p.devClient = true }()
	}
	tmp, err := os.MkdirTemp("", "nsgo-minigame")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	wasm := filepath.Join(tmp, "app.wasm")
	env, err := miniProgramJSONEnv(ctx, p.Dir, []string{"GOOS=js", "GOARCH=wasm"})
	if err != nil {
		return err
	}
	use := ""
	if w := p.MiniGame.WebGL; w == nil || !*w {
		if use, err = shaderUse(ctx, p, env, minigameTags...); err != nil {
			return err
		}
	}
	s := mg.screen(p, use)
	tags, gl := s.tags, s.gl
	if s.warning != "" {
		warnIn(ctx, "%s", s.warning)
	} else if s.detail != "" {
		detailIn(ctx, "%s", s.detail)
	}
	// What an earlier build or a packing tool wrote would count against the limits; the project file stays, keeping the AppID a developer tool wrote.
	for _, name := range []string{"nsgo", miniprogramSubpackage, "resources", "subpackages"} {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	lazySpecs, lazySubs := wasmLazySpecs(ctx, p, env, tags)
	var bundle miniProgramBundle
	if shouldSplitMiniProgram(p, lazySpecs) {
		stage(ctx, "compiling and splitting WebAssembly module")
		raw, err := buildMiniProgramRaw(ctx, p, wasm, env, tags, nil, true)
		if err != nil {
			return err
		}
		limit := int(mg.limits().Subpackage)
		if limit > 0 {
			limit -= 64 << 10
		}
		if bundle, err = splitMiniProgramWasm(raw, p.Wasm, lazySpecs, lazySubs, p.MiniGame.Subpackages, limit); err != nil {
			return err
		}
	} else {
		module, err := buildMiniProgramModule(ctx, p, wasm, env, tags, nil)
		if err != nil {
			return err
		}
		bundle = miniProgramBundle{Primary: module}
	}
	stage(ctx, "writing the project")
	layout, wasmChunks, err := writeMiniGameBundle(p, mg, dir, bundle, gl)
	if err != nil {
		return err
	}
	switch _, from := mg.appID(p, dir); from {
	case appIDMiniProgram:
		mg.warnMiniProgramAppID(ctx)
	case appIDTourist:
		if w := mg.touristWarning(); w != "" {
			warnIn(ctx, "%s", w)
		}
	}
	if bundle.Split == nil && mg.checkSizes(measurePackages(dir)) != nil {
		stage(ctx, "compiling Go without inlining")
		module, err := buildMiniProgramModule(ctx, p, wasm, env, tags, []string{"-gcflags=all=-l"})
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(dir, miniprogramSubpackage, "app.wasm.br"), module); err != nil {
			return err
		}
		// The module's size weighs the loader's progress.
		if err := writeMiniGameConfig(p, mg, dir, layout, wasmChunks, gl); err != nil {
			return err
		}
	}
	return mg.checkSizes(measurePackages(dir))
}

// checkSizes refuses packages past mg's limits, naming the package, its size and the limit.
func (mg miniGamePlatform) checkSizes(z packageSizes) error {
	limits := mg.limits()
	if z.main > limits.Main {
		msg := fmt.Sprintf("the main package is %s, past the %s a %s mini game's main package holds", formatSize(z.main), formatSize(limits.Main), mg.title)
		if len(z.biggest) == 0 {
			return errors.New(msg)
		}
		names := make([]string, len(z.biggest))
		for i, f := range z.biggest {
			names[i] = fmt.Sprintf("%s (%s)", f.path, formatSize(f.size))
		}
		return fmt.Errorf("%s; its biggest resources are %s: move resources into subpackages with nsgo.yaml's minigame.subpackages, each a name and the resources it takes, preload: true for those the game shows first", msg, strings.Join(names, ", "))
	}
	if limits.Subpackage > 0 {
		if z.module > limits.Subpackage {
			return fmt.Errorf("the module's subpackage (%s) is %s, past the %s a %s mini game's subpackage holds; leave out what the game does not show on phones",
				miniprogramSubpackage, formatSize(z.module), formatSize(limits.Subpackage), mg.title)
		}
		names := make([]string, 0, len(z.subpackages))
		for name := range z.subpackages {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			if n := z.subpackages[name]; n > limits.Subpackage {
				return fmt.Errorf("subpackage %s is %s, past the %s a %s mini game's subpackage holds", name, formatSize(n), formatSize(limits.Subpackage), mg.title)
			}
		}
	}
	if total := z.total(); total > limits.Total {
		return fmt.Errorf("the mini game is %s, past the %s a %s mini game holds in all its packages (the module is %s compressed)",
			formatSize(total), formatSize(limits.Total), mg.title, formatSize(z.module))
	}
	return nil
}

// minigameConfig is nsgo/config.js: what the runtime starts the game with.
type minigameConfig struct {
	Platform   string          `json:"platform"`
	Wasm       string          `json:"wasm"`
	WasmChunks *miniWasmChunks `json:"wasmChunks,omitempty"`
	Subpackage string          `json:"subpackage"`
	// ModuleBytes is the module subpackage's size, its share of the loader's progress.
	ModuleBytes int64 `json:"moduleBytes"`
	// Subpackages are nsgo.yaml's minigame.subpackages as laid out, and Assets the subpackage each resource moved into one is in, by its path under resources/.
	Subpackages []resourceSubpackage `json:"subpackages"`
	Assets      map[string]string    `json:"assets"`
	// Loader is the colors the runtime paints its progress bar in while the module and the preloaded subpackages load.
	Loader minigameLoader `json:"loader"`
	// OpenData is the open data context's directory when the game declares one for the friend ranking.
	OpenData string            `json:"openData,omitempty"`
	Env      map[string]string `json:"env"`
	// WebGL is set for a game built with shaders (minigameGPUTags): the runtime tries the host's WebGL 2 before its loader takes a context on the screen, the one Go then draws with.
	WebGL bool `json:"webgl"`
}

// minigameLoader is the loader's colors, #RRGGBB, from nsgo.yaml's launch_screen; empty ones follow the system's appearance.
type minigameLoader struct {
	Background string `json:"background"`
	Progress   string `json:"progress"`
}

// miniGameOpenData is the directory of the open data context NSGo's friend ranking runs in (minigame/nsgo-open), which game.json declares when nsgo.yaml sets minigame.friend_ranking.
const miniGameOpenData = "nsgo-open"

// miniGameShared are the mini programs' runtime files a mini game runs too: runtime.js for its codecs, loaders and Go's global object, and what it requires.
var miniGameShared = []string{"api.js", "canvases.js", "host.js", "pixels.js", "random.js", "runtime.js", "signin.js", "speak.js", "tree.js", "updates.js"}

// writeMiniGame writes the runtime, module and project files for mg to dir, with the resources laid out into nsgo.yaml's subpackages, and returns that layout; gl is set for a module built with shaders. A project written before keeps its AppID, as a mini program's does.
func writeMiniGame(p *project, mg miniGamePlatform, dir string, module []byte, gl bool) (resourceLayout, error) {
	layout, _, err := writeMiniGameBundle(p, mg, dir, miniProgramBundle{Primary: module}, gl)
	return layout, err
}

func writeMiniGameBundle(p *project, mg miniGamePlatform, dir string, bundle miniProgramBundle, gl bool) (resourceLayout, *miniWasmChunks, error) {
	err := fs.WalkDir(minigameRuntime, "minigame", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.HasPrefix(path, "minigame/"+miniGameOpenData+"/") && !p.MiniGame.FriendRanking {
			return nil
		}
		data, err := minigameRuntime.ReadFile(path)
		if err != nil {
			return err
		}
		return writeFile(filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(path, "minigame/"))), data)
	})
	if err != nil {
		return resourceLayout{}, nil, err
	}
	for _, name := range miniGameShared {
		data, err := miniprogramRuntime.ReadFile("miniprogram/common/nsgo/" + name)
		if err != nil {
			return resourceLayout{}, nil, err
		}
		if err := writeFile(filepath.Join(dir, "nsgo", name), data); err != nil {
			return resourceLayout{}, nil, err
		}
	}
	if err := writeFile(filepath.Join(dir, "nsgo", "atlas.js"), slices.Concat(atlasJS, []byte("\nmodule.exports = drawAtlas\n"))); err != nil {
		return resourceLayout{}, nil, err
	}
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return resourceLayout{}, nil, err
	}
	exec, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(goroot)), "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return resourceLayout{}, nil, err
	}
	if err := writeFile(filepath.Join(dir, "nsgo", "wasm_exec.js"), miniprogramExec(exec)); err != nil {
		return resourceLayout{}, nil, err
	}
	sub := filepath.Join(dir, miniprogramSubpackage)
	if err := writeFile(filepath.Join(sub, "app.wasm.br"), bundle.Primary); err != nil {
		return resourceLayout{}, nil, err
	}
	// A subpackage directory runs its game.js when it loads.
	if err := writeMiniGameSubpackageEntry(sub); err != nil {
		return resourceLayout{}, nil, err
	}
	if err := copyResources(p, filepath.Join(dir, "resources")); err != nil {
		return resourceLayout{}, nil, err
	}
	layout, err := layoutResourceSubpackages(dir, "minigame.subpackages", p.MiniGame.Subpackages, writeMiniGameSubpackageEntry)
	if err != nil {
		return layout, nil, err
	}
	wasmChunks, err := layoutSplitSubpackages(dir, bundle.Split, "", writeMiniGameSubpackageEntry, &layout)
	if err != nil {
		return layout, nil, err
	}
	if err := writeMiniGameConfig(p, mg, dir, layout, wasmChunks, gl); err != nil {
		return layout, nil, err
	}
	files := map[string]any{"game.json": mg.game(p, layout), mg.project: mg.projectFile(p, dir)}
	for name, v := range files {
		data, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return resourceLayout{}, nil, err
		}
		if err := writeFile(filepath.Join(dir, name), append(data, '\n')); err != nil {
			return resourceLayout{}, nil, err
		}
	}
	return layout, wasmChunks, nil
}

// writeMiniGameSubpackageEntry writes the game.js stub a mini game subpackage folder runs when it loads.
func writeMiniGameSubpackageEntry(root string) error {
	return writeFile(filepath.Join(root, "game.js"), []byte("module.exports = {}\n"))
}

// writeMiniGameConfig writes nsgo/config.js, what the runtime starts the game with, after the module and the resources are laid out, as it holds their sizes.
func writeMiniGameConfig(p *project, mg miniGamePlatform, dir string, layout resourceLayout, wasmChunks *miniWasmChunks, gl bool) error {
	cfg := minigameConfig{Platform: mg.name, Wasm: miniprogramSubpackage + "/app.wasm.br", WasmChunks: wasmChunks, Subpackage: miniprogramSubpackage,
		ModuleBytes: dirSize(filepath.Join(dir, miniprogramSubpackage)), Subpackages: layout.subpackages, Assets: layout.assets, Env: map[string]string{}, WebGL: gl}
	if cfg.Subpackages == nil {
		cfg.Subpackages = []resourceSubpackage{}
	}
	if cfg.Assets == nil {
		cfg.Assets = map[string]string{}
	}
	if s := p.LaunchScreen; s != nil {
		cfg.Loader = minigameLoader{Background: s.Background, Progress: s.Progress}
	}
	if p.MiniGame.FriendRanking {
		cfg.OpenData = miniGameOpenData
	}
	if p.Updates.Channel != "" {
		cfg.Env["NSGO_UPDATE_CHANNEL"] = p.Updates.Channel
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, "nsgo", "config.js"), fmt.Appendf(nil, "module.exports = %s\n", data))
}

// miniGameScreen is how a mini game's screen draws: the tags it builds with, whether through WebGL 2, and what the build tells the developer about it.
type miniGameScreen struct {
	tags []string
	gl   bool
	// detail is said under the build's step, unless warning, which repeats it, is said in its place.
	detail, warning string
}

// screen decides p's screen on mg from nsgo.yaml's minigame.webgl, else from use, what shaderUse found: WebGL 2 with the shader compilers for a game that links gpu or compiles shaders, the 2D screen with nsgo_noshader otherwise. Every message on WebGL 2 names what put the game there and minigame.webgl, the way out.
func (mg miniGamePlatform) screen(p *project, use string) miniGameScreen {
	webgl := p.MiniGame.WebGL
	if webgl != nil && !*webgl {
		s := miniGameScreen{tags: minigameTags}
		if use != "" {
			s.detail = fmt.Sprintf("drawing in 2D as minigame.webgl is false, though %s draws with shaders: without the shader compilers they report errors.ErrUnsupported, and core's Must compilers panic", use)
		}
		return s
	}
	why := "as minigame.webgl is true"
	if webgl == nil {
		if use == "" {
			return miniGameScreen{tags: minigameTags}
		}
		why = "for " + use + " (minigame.webgl: false keeps the 2D screen)"
	}
	s := miniGameScreen{tags: minigameGPUTags, gl: true, detail: "drawing with WebGL 2 " + why}
	// WeChat on iOS has WebGL 2 only in its high-performance modes (high-performance from iOS 15, high-performance+ from iOS 14), and without one an iPhone shows none of the game's shader views, effects and GPU views.
	if mg.name == "wechat" && !p.MiniGame.IOSHighPerformance {
		s.warning = s.detail + "; WeChat on iOS has WebGL 2 only in its high-performance mode (iOS 15 and later), which minigame.ios_high_performance turns on: without it, iPhones show none of this game's shader views, effects and GPU views"
	}
	return s
}

// game is mg's game.json: the orientation, the subpackages (the module's, then nsgo.yaml's, each root a folder ending in a slash) under the key mg reads, the network timeouts, and the friend ranking's open data context when nsgo.yaml asks for it.
func (mg miniGamePlatform) game(p *project, layout resourceLayout) map[string]any {
	orientation := p.MiniGame.Orientation
	if orientation == "" {
		orientation = "portrait"
	}
	subpackages := []any{map[string]any{"name": miniprogramSubpackage, "root": miniprogramSubpackage + "/"}}
	for _, s := range layout.subpackages {
		subpackages = append(subpackages, map[string]any{"name": s.Name, "root": s.Root})
	}
	game := map[string]any{
		"deviceOrientation": orientation,
		mg.subpackagesKey:   subpackages,
		"networkTimeout":    map[string]any{"request": 60000, "connectSocket": 60000, "uploadFile": 60000, "downloadFile": 60000},
	}
	if mg.name == "wechat" && p.MiniGame.IOSHighPerformance {
		game["iOSHighPerformance"] = true
	}
	if p.MiniGame.FriendRanking {
		game["openDataContext"] = miniGameOpenData
	}
	return game
}

// Where a mini game's AppID came from.
const (
	appIDMiniGame = iota
	appIDKept
	appIDMiniProgram
	appIDTourist
)

// appID is mg's AppID and where it came from: nsgo.yaml's minigame.appid, else the one the project file holds, which a developer tool wrote, else its miniprogram.appid, else mg's tourist one. A mini game's AppID is never its mini program's, as the platforms register games apart, so the mini program's comes after the kept one and build warns when it is taken.
func (mg miniGamePlatform) appID(p *project, dir string) (string, int) {
	if id := p.MiniGame.AppID[mg.name]; id != "" {
		return id, appIDMiniGame
	}
	var kept struct {
		AppID string `json:"appid"`
	}
	if data, err := os.ReadFile(filepath.Join(dir, mg.project)); err == nil && json.Unmarshal(data, &kept) == nil && kept.AppID != "" && kept.AppID != mg.tourist {
		if id := p.MiniProgram.AppID[mg.name]; id == "" || kept.AppID != id {
			return kept.AppID, appIDKept
		}
	}
	if id := p.MiniProgram.AppID[mg.name]; id != "" {
		return id, appIDMiniProgram
	}
	return mg.tourist, appIDTourist
}

// warnMiniProgramAppID warns that appID took nsgo.yaml's miniprogram.appid for mg, as build and publish do.
func (mg miniGamePlatform) warnMiniProgramAppID(ctx context.Context) {
	warnIn(ctx, "the %s mini game takes miniprogram.appid.%s, a mini program's AppID, which a game project does not open with: set minigame.appid.%s to the game's own", mg.title, mg.name, mg.name)
}

// touristWarning is what build tells a game that has no AppID on mg, empty when nothing: WeChat's developer tool opens a mini program with touristappid but refuses a mini game with it ("不存在此 AppID", WeChat DevTools 2.02.2609250 on 2026-12-04), so a game needs its own AppID or a test account's from the sandbox.
func (mg miniGamePlatform) touristWarning() string {
	if mg.tourist == "" {
		return ""
	}
	return fmt.Sprintf("the %s mini game has no AppID, so its project takes %s, which %s's developer tool does not open a game with: set minigame.appid.%s to the game's AppID, or to a test account's from https://developers.weixin.qq.com/sandbox", mg.title, mg.tourist, mg.title, mg.name)
}

// projectFile is the project file mg's developer tool reads, a game's.
func (mg miniGamePlatform) projectFile(p *project, dir string) map[string]any {
	project := map[string]any{
		"description": p.Name + " (" + p.ID + "), an NSGo game",
		"projectname": p.Name,
		"compileType": "game",
		// urlCheck is off while the game is developed; a released mini game lists its domains.
		"setting":     map[string]any{"es6": true, "enhance": true, "minified": true, "urlCheck": false},
		"packOptions": map[string]any{"ignore": []any{}, "include": []any{}},
	}
	if id, _ := mg.appID(p, dir); id != "" {
		project["appid"] = id
	}
	if mg.name == "wechat" {
		project["libVersion"] = "3.0.0"
	}
	return project
}

// minigameSession writes the project into the dev cache and opens it in mg's developer tool, as a mini program's session does.
func minigameSession(mg miniGamePlatform, opts devOptions) session {
	dir := func(p *project) string { return p.cache("dev", "minigame_"+mg.name) }
	mp := mg.miniProgramPlatform()
	opened := false
	return session{
		build: func(ctx context.Context, p *project) error {
			configureMiniProgramDev(p, opts)
			return buildMiniGame(ctx, p, mg, dir(p))
		},
		start: func(ctx context.Context, p *project) (app, error) {
			running := app{stop: func() {}}
			if opened && mg.name != "wechat" {
				return running, nil
			}
			note("%s", rel(dir(p)))
			if err := openMiniProgramProject(ctx, mp, dir(p)); err != nil {
				return running, err
			}
			opened = true
			return running, nil
		},
	}
}
