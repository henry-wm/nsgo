package project_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/project"
	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

func writeYAML(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "nsgo.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testPublicKey(t *testing.T) string {
	t.Helper()
	key, err := updatekey.Generate(updatekey.Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	return key.Public().String()
}

func TestLoadMissingFile(t *testing.T) {
	_, err := project.Load(t.TempDir())
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load(empty dir) error = %v, want os.ErrNotExist", err)
	}
}

func TestWindowsRemoveOnUninstall(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "name: App\nwindows:\n  remove_on_uninstall: [engine, cache/pages]\n")
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Windows.RemoveOnUninstall; !slices.Equal(got, []string{"engine", "cache/pages"}) {
		t.Fatalf("remove_on_uninstall = %q", got)
	}
	for _, name := range []string{"", ".", "..", "../other", "/other", "a/../b", "a//b", "a/", "a/./b", `a\b`, "C:/other", "a:b", "*.db", "a?", "foo./bar", "foo /bar", "NUL.txt", "a/com1"} {
		writeYAML(t, dir, "name: App\nwindows:\n  remove_on_uninstall: ['"+name+"']\n")
		if _, err := project.Load(dir); err == nil || !strings.Contains(err.Error(), "windows.remove_on_uninstall") {
			t.Errorf("remove_on_uninstall %q returned %v", name, err)
		}
	}
}

func TestLoadWebStorage(t *testing.T) {
	dir := t.TempDir()
	for _, storage := range []string{"localstorage", "indexeddb", "invalid"} {
		writeYAML(t, dir, "name: My Game\nweb:\n  storage: "+storage+"\n")
		cfg, err := project.Load(dir)
		if storage == "invalid" {
			if err == nil || !strings.Contains(err.Error(), "web.storage") {
				t.Fatalf("invalid storage: %v", err)
			}
		} else if err != nil || cfg.Web.Storage != storage {
			t.Fatalf("web.storage %q: config = %v, error = %v", storage, cfg, err)
		}
	}
}

func TestLoadWebCompress(t *testing.T) {
	dir := t.TempDir()
	for _, compress := range []string{"", "gzip", "brotli", "off", "zstd"} {
		yaml := "name: My Game\n"
		if compress != "" {
			yaml += "web:\n  compress: " + compress + "\n"
		}
		writeYAML(t, dir, yaml)
		cfg, err := project.Load(dir)
		if compress == "zstd" {
			if err == nil || !strings.Contains(err.Error(), "web.compress") {
				t.Fatalf("invalid compress: %v", err)
			}
		} else if err != nil || cfg.Web.Compress != compress {
			t.Fatalf("web.compress %q: config = %v, error = %v", compress, cfg, err)
		}
	}
}

func TestLoadDefaults(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "name: My Game\n")

	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Dir != dir {
		t.Errorf("Dir = %q, want %q", cfg.Dir, dir)
	}
	if cfg.Name != "My Game" {
		t.Errorf("Name = %q, want %q", cfg.Name, "My Game")
	}
	if cfg.ID != "dev.nsgo.MyGame" || !cfg.DefaultID() {
		t.Errorf("ID = %q (DefaultID=%v), want dev.nsgo.MyGame (true)", cfg.ID, cfg.DefaultID())
	}
	if cfg.Version != "0.0.0" || cfg.BundleVersion() != "0.0.0" {
		t.Errorf("Version = %q BundleVersion = %q, want 0.0.0", cfg.Version, cfg.BundleVersion())
	}
	if cfg.Dev.Target != "native" {
		t.Errorf("Dev.Target = %q, want native", cfg.Dev.Target)
	}
	if want := filepath.Join(dir, "dist"); cfg.Build.Output != want {
		t.Errorf("Build.Output = %q, want %q", cfg.Build.Output, want)
	}
	if want := filepath.Join(dir, "locales"); cfg.I18n.Dir != want {
		t.Errorf("I18n.Dir = %q, want %q", cfg.I18n.Dir, want)
	}
	if cfg.I18n.Source != "en" {
		t.Errorf("I18n.Source = %q, want en", cfg.I18n.Source)
	}
	if cfg.Channel() != project.ChannelNone {
		t.Errorf("Channel() = %q, want %q", cfg.Channel(), project.ChannelNone)
	}
	if !cfg.HotReload() {
		t.Error("HotReload() = false, want true by default")
	}
	if cfg.OpenOutput() {
		t.Error("OpenOutput() = true, want false by default")
	}
	if !cfg.UpdatesAutomatic() {
		t.Error("UpdatesAutomatic() = false, want true by default")
	}
	if cfg.TagPrefix() != "v" {
		t.Errorf("TagPrefix() = %q, want v", cfg.TagPrefix())
	}
	if cfg.AllTargets() {
		t.Error("AllTargets() = true, want false")
	}
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	if want := []string{"macos_" + arch}; !slices.Equal(cfg.Build.Targets, want) {
		t.Errorf("Build.Targets = %v, want %v", cfg.Build.Targets, want)
	}
}

func TestLoadExplicitFieldsAndPaths(t *testing.T) {
	dir := t.TempDir()
	absOut := filepath.Join(t.TempDir(), "out")
	if err := os.MkdirAll(filepath.Join(dir, "packs", "levels"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeYAML(t, dir, `name: Orbit
id: com.example.orbit
version: 1.2.3
build_number: 42
game: true
gamepad: true
appearance: dark
build:
  output: `+absOut+`
  targets: [windows, web]
  tags: [demo, timetzdata]
  skip_installers: [macos]
  open: true
dev:
  target: web
  hot_reload: false
release:
  github: acme/orbit
  tag_prefix: ""
steam:
  app_id: 480
itch:
  project: acme/orbit
  channels:
    web: html5
store:
  dir: metadata/store
  data_safety: metadata/play/data_safety.csv
windows:
  store:
    app_id: 9NBLGGH4R315
    identity: 12345Acme.Orbit
    publisher: CN=00000000-0000-0000-0000-000000000000
    publisher_name: Acme
linux:
  share: packaging/share
  categories: [ActionGame]
mobile:
  asset_packs:
    - name: levels
      dir: packs/levels
      delivery: install-time
apple:
  info:
    NSCameraUsageDescription: Scans QR codes.
    LSMinimumSystemVersion: "14.0"
macos:
  entitlements:
    com.apple.security.network.client: true
sign:
  profile: profiles/app.mobileprovision
  watch_profile: profiles/watch.mobileprovision
`)

	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DefaultID() {
		t.Error("DefaultID() = true for explicit id")
	}
	if cfg.BundleVersion() != "42" {
		t.Errorf("BundleVersion() = %q, want 42", cfg.BundleVersion())
	}
	if cfg.Build.Output != absOut {
		t.Errorf("Build.Output = %q, want %q", cfg.Build.Output, absOut)
	}
	if want := []string{"windows_arm64", "windows_x64", "web"}; !slices.Equal(cfg.Build.Targets, want) {
		t.Errorf("Build.Targets = %v, want %v", cfg.Build.Targets, want)
	}
	if cfg.HotReload() || !cfg.OpenOutput() {
		t.Errorf("HotReload=%v OpenOutput=%v, want false true", cfg.HotReload(), cfg.OpenOutput())
	}
	if cfg.TagPrefix() != "" {
		t.Errorf("TagPrefix() = %q, want empty string", cfg.TagPrefix())
	}
	if cfg.Steam.AppID != 480 {
		t.Errorf("Steam.AppID = %d, want 480", cfg.Steam.AppID)
	}
	if cfg.Itch.Project != "acme/orbit" || cfg.Itch.Channels["web"] != "html5" {
		t.Errorf("Itch = %+v", cfg.Itch)
	}
	if want := filepath.Join(dir, "metadata", "store"); cfg.Store.Dir != want {
		t.Errorf("Store.Dir = %q, want %q", cfg.Store.Dir, want)
	}
	if want := filepath.Join(dir, "metadata", "play", "data_safety.csv"); cfg.Store.DataSafety != want {
		t.Errorf("Store.DataSafety = %q, want %q", cfg.Store.DataSafety, want)
	}
	if cfg.Windows.Store.AppID != "9NBLGGH4R315" || cfg.Windows.Store.Identity != "12345Acme.Orbit" {
		t.Errorf("Windows.Store = %+v", cfg.Windows.Store)
	}
	if want := filepath.Join(dir, "packaging", "share"); cfg.Linux.Share != want {
		t.Errorf("Linux.Share = %q, want %q", cfg.Linux.Share, want)
	}
	if want := filepath.Join(dir, "packs", "levels"); cfg.Mobile.AssetPacks[0].Dir != want {
		t.Errorf("AssetPacks[0].Dir = %q, want %q", cfg.Mobile.AssetPacks[0].Dir, want)
	}
	if cfg.MacOSCategory() != "public.app-category.games" {
		t.Errorf("MacOSCategory() = %q, want public.app-category.games", cfg.MacOSCategory())
	}
	if !slices.Contains(cfg.LinuxCategories(), "Game") {
		t.Errorf("LinuxCategories() = %v, want Game included", cfg.LinuxCategories())
	}
	if want := filepath.Join(dir, "profiles", "app.mobileprovision"); cfg.Sign.Profile != want {
		t.Errorf("Sign.Profile = %q, want %q", cfg.Sign.Profile, want)
	}
	if want := filepath.Join(dir, "profiles", "watch.mobileprovision"); cfg.Sign.WatchProfile != want {
		t.Errorf("Sign.WatchProfile = %q, want %q", cfg.Sign.WatchProfile, want)
	}
}

func TestLoadPluginsIgnoresUnknownFields(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "name: App\nfuture: [x]\ndev:\n  later: true\nplugins:\n  example.com/nsgo-gen:\n    mode: fast\n")
	if _, err := project.Load(dir); err == nil {
		t.Fatal("Load accepted unknown fields")
	}
	cfg, err := project.LoadPlugins(dir)
	if err != nil {
		t.Fatal(err)
	}
	plugins, err := cfg.ParsePlugins()
	if err != nil || len(plugins) != 1 || plugins[0].Tool != "example.com/nsgo-gen" {
		t.Fatalf("ParsePlugins = %+v, %v; want example.com/nsgo-gen", plugins, err)
	}
}

func TestLoadStrictUnknownKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		yaml string
		want string
	}{
		{"top-level typo", "name: App\nverison: 1.0.0\n", "verison"},
		{"nested typo", "name: App\nupdates:\n  chanel: steam\n", "chanel"},
		{"android typo", "name: App\nandroid:\n  permisions: [CAMERA]\n", "permisions"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeYAML(t, dir, tc.yaml)
			_, err := project.Load(dir)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want error mentioning %q", err, tc.want)
			}
		})
	}
}

func TestLoadLinuxMaintainerLineBreak(t *testing.T) {
	for _, tc := range []struct {
		name string
		yaml string
		want string
	}{
		{"newline field injection", "name: App\nlinux:\n  maintainer: \"Victim <v@example.com>\\nDepends: attacker-pkg\\nConflicts: victim-app\"\n", "linux.maintainer"},
		{"carriage return", "name: App\nlinux:\n  maintainer: \"Victim\\rName\"\n", "linux.maintainer"},
		{"line separator", "name: App\nlinux:\n  maintainer: \"Victim\\u2028Name\"\n", "linux.maintainer"},
		{"name fallback with newline", "name: \"App\\nDepends: evil\"\n", "name"},
		{"name newline with clean maintainer", "name: \"App\\nDepends: evil\"\nlinux:\n  maintainer: Jane <jane@example.com>\n", "name"},
		{"tab in maintainer", "name: App\nlinux:\n  maintainer: \"Jane\\tDoe <jane@example.com>\"\n", ""},
		{"plain maintainer", "name: App\nlinux:\n  maintainer: Jane Doe <jane@example.com>\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeYAML(t, dir, tc.yaml)
			_, err := project.Load(dir)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Load rejected a legitimate maintainer: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want refusal mentioning %q", err, tc.want)
			}
		})
	}
}

func TestLoadIdentityFields(t *testing.T) {
	for _, tc := range []struct {
		name string
		yaml string
		want string
	}{
		{"name with slash", "name: \"../../tmp/victim\"\n", "name"},
		{"name with backslash", "name: \"a\\\\b\"\n", "name"},
		{"name with control", "name: \"a\\nb\"\n", "name"},
		{"name with both quotes", "name: \"a'\\\"b\"\n", "name"},
		{"id with slash", "name: App\nid: \"../../tmp/victim\"\n", "id"},
		{"id with both quotes", "name: App\nid: \"a'\\\" -X core.appName=PWNED\"\n", "id"},
		{"id with space", "name: App\nid: \"dev.example app\"\n", "id"},
		{"version with slash", "name: App\nversion: \"../../../tmp/victim\"\n", "version"},
		{"version with both quotes", "name: App\nversion: \"1'\\\"2\"\n", "version"},
		{"version with space", "name: App\nversion: \"1.0 beta\"\n", "version"},
		{"app clip name with slash", "name: App\nid: dev.example.app\napp_clip:\n  name: \"../../tmp/victim\"\n", "app_clip.name"},
		{"app clip name with both quotes", "name: App\nid: dev.example.app\napp_clip:\n  name: \"Clip'\\\"x\"\n", "app_clip.name"},
		{"keyboard name with both quotes", "name: App\nid: dev.example.app\nkeyboard:\n  main: ./kb\n  language: en\n  name: \"K'\\\"x\"\n", "keyboard.name"},
		{"keyboard name with slash", "name: App\nid: dev.example.app\nkeyboard:\n  main: ./kb\n  language: en\n  name: \"a/b\"\n", "keyboard.name"},
		{"name is dotdot", "name: \"..\"\n", "name"},
		{"id is dot", "name: App\nid: \".\"\n", "id"},
		{"apostrophe name", "name: Bob's Notes\nid: dev.example.notes\nversion: 1.2.3-beta.1\n", ""},
		{"plain", "name: My Game\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeYAML(t, dir, tc.yaml)
			_, err := project.Load(dir)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Load rejected a legitimate config: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want refusal mentioning %q", err, tc.want)
			}
		})
	}
}

func TestLoadReleaseGitHubChars(t *testing.T) {
	for _, tc := range []struct {
		name string
		yaml string
		want string
	}{
		{"quote breakout", "name: App\nrelease:\n  github: \"o/p' -X main.pwned=INJECTED -X 'q.z=\"\n", "release.github"},
		{"double quote", "name: App\nrelease:\n  github: 'o/p\"x'\n", "release.github"},
		{"space", "name: App\nrelease:\n  github: \"o/p name\"\n", "release.github"},
		{"control char", "name: App\nrelease:\n  github: \"o/p\\nbar\"\n", "release.github"},
		{"url query", "name: App\nrelease:\n  github: \"o/p?foo=bar\"\n", "release.github"},
		{"url fragment", "name: App\nrelease:\n  github: \"o/p#frag\"\n", "release.github"},
		{"percent encoding", "name: App\nrelease:\n  github: \"o/p%2fbar\"\n", "release.github"},
		{"backslash", "name: App\nrelease:\n  github: \"o/p\\\\bar\"\n", "release.github"},
		{"pipe delimiter", "name: App\nrelease:\n  github: \"o/p|latest|evil\"\n", "release.github"},
		{"at sign", "name: App\nrelease:\n  github: \"o@evil.com/p\"\n", "release.github"},
		{"shell metachar", "name: App\nrelease:\n  github: \"o/p$(id)\"\n", "release.github"},
		{"owner dot traversal", "name: App\nrelease:\n  github: \"../p\"\n", "release.github"},
		{"repo dot traversal", "name: App\nrelease:\n  github: \"o/..\"\n", "release.github"},
		{"repo single dot", "name: App\nrelease:\n  github: \"o/.\"\n", "release.github"},
		{"leading hyphen owner", "name: App\nrelease:\n  github: \"-o/p\"\n", "release.github"},
		{"empty owner", "name: App\nrelease:\n  github: \"/p\"\n", "release.github"},
		{"empty repo", "name: App\nrelease:\n  github: \"o/\"\n", "release.github"},
		{"extra slash", "name: App\nrelease:\n  github: \"o/p/q\"\n", "release.github"},
		{"plain owner/name", "name: App\nrelease:\n  github: example/hello\n", ""},
		{"hyphens underscores dots", "name: App\nrelease:\n  github: my_org-1/my.repo_2-rc\n", ""},
		{"dot-prefixed repo", "name: App\nrelease:\n  github: nsgo-dev/.github\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeYAML(t, dir, tc.yaml)
			_, err := project.Load(dir)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Load rejected a legitimate release.github: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want refusal mentioning %q", err, tc.want)
			}
		})
	}
}

func TestLoadDevServices(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, `name: App
dev:
  services:
    - name: db
      run: docker compose up db
      ready: docker compose exec -T db pg_isready -U app -d app
    - name: server
      run: go run ./cmd/server
      ready: http://127.0.0.1:8080/healthz
      watch: [server, cmd/server]
  env:
    SERVER_URL: http://localhost:8080
`)
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(cfg.Dev.Services); got != 2 {
		t.Fatalf("len(Dev.Services) = %d, want 2", got)
	}
	server := cfg.Dev.Services[1]
	if server.Name != "server" || server.Run != "go run ./cmd/server" || server.Ready != "http://127.0.0.1:8080/healthz" {
		t.Errorf("Dev.Services[1] = %+v", server)
	}
	if want := []string{filepath.Join(dir, "server"), filepath.Join(dir, "cmd", "server")}; !slices.Equal(server.Watch, want) {
		t.Errorf("Dev.Services[1].Watch = %v, want %v", server.Watch, want)
	}
	if got := cfg.Dev.Env["SERVER_URL"]; got != "http://localhost:8080" {
		t.Errorf("Dev.Env[SERVER_URL] = %q", got)
	}
}

func TestDevServicesValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		dev  string
		want string
	}{
		{"no name", "  services: [{run: x}]\n", `name ""`},
		{"bad name", "  services: [{name: my db, run: x}]\n", `name "my db"`},
		{"same name", "  services: [{name: db, run: x}, {name: db, run: y}]\n", "two services are named db"},
		{"no run", "  services: [{name: db}]\n", "db has no run command"},
		{"ready without port", "  services: [{name: db, run: x, ready: localhost}]\n", "must be a host:port"},
		{"ready neither address nor command", "  services: [{name: db, run: x, ready: pg_isready}]\n", "or a command line with its arguments"},
		{"ready port out of range", "  services: [{name: db, run: x, ready: 'localhost:70000'}]\n", "no port from 1 to 65535"},
		{"ready other scheme", "  services: [{name: db, run: x, ready: 'postgres://localhost:5432'}]\n", "http or https URL"},
		{"empty watch", "  services: [{name: db, run: x, watch: ['']}]\n", "watch entry 1 is empty"},
		{"env name with =", "  env: {'A=B': x}\n", `"A=B" is not an environment variable's name`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeYAML(t, dir, "name: App\ndev:\n"+tc.dev)
			_, err := project.Load(dir)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want error mentioning %q", err, tc.want)
			}
		})
	}
}

func TestChannelAndUpdatesValidation(t *testing.T) {
	pubKey := testPublicKey(t)

	for _, tc := range []struct {
		name        string
		yaml        string
		wantChannel string
		wantFeed    string
		wantErr     string
	}{
		{
			name:        "default without key is none",
			yaml:        "name: App\n",
			wantChannel: project.ChannelNone,
		},
		{
			name:        "default with key is direct",
			yaml:        "name: App\nupdates:\n  key: " + pubKey + "\n",
			wantChannel: project.ChannelDirect,
		},
		{
			name:        "direct with feed normalizes trailing slash",
			yaml:        "name: App\nupdates:\n  key: " + pubKey + "\n  feed: https://releases.example.com/app\n",
			wantChannel: project.ChannelDirect,
			wantFeed:    "https://releases.example.com/app/",
		},
		{
			name:        "explicit store channel",
			yaml:        "name: App\nupdates:\n  channel: store\n",
			wantChannel: project.ChannelStore,
		},
		{
			name:        "explicit steam channel",
			yaml:        "name: App\nupdates:\n  channel: steam\n",
			wantChannel: project.ChannelSteam,
		},
		{
			name:        "explicit none overrides key",
			yaml:        "name: App\nupdates:\n  key: " + pubKey + "\n  channel: none\n",
			wantChannel: project.ChannelNone,
		},
		{
			name:    "invalid channel",
			yaml:    "name: App\nupdates:\n  channel: beta\n",
			wantErr: `channel "beta"`,
		},
		{
			name:    "feed without key and empty channel",
			yaml:    "name: App\nupdates:\n  feed: https://example.com/\n",
			wantErr: "key holds no public key",
		},
		{
			name:    "invalid key",
			yaml:    "name: App\nupdates:\n  key: not-a-key\n",
			wantErr: "updates: key:",
		},
		{
			name:        "mirrors",
			yaml:        "name: App\nupdates:\n  key: " + pubKey + "\n  mirrors: [https://mirror.example/, https://cdn.example/p/]\n",
			wantChannel: project.ChannelDirect,
		},
		{
			name:    "non-https mirror",
			yaml:    "name: App\nupdates:\n  key: " + pubKey + "\n  mirrors: [http://mirror.example/]\n",
			wantErr: "not an https URL prefix",
		},
		{
			name:    "mirrors without key and empty channel",
			yaml:    "name: App\nupdates:\n  mirrors: [https://mirror.example/]\n",
			wantErr: "key holds no public key",
		},
		{
			name:    "non-https feed",
			yaml:    "name: App\nupdates:\n  key: " + pubKey + "\n  feed: http://example.com/\n",
			wantErr: "not an https URL",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeYAML(t, dir, tc.yaml)
			cfg, err := project.Load(dir)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Load error = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.Channel(); got != tc.wantChannel {
				t.Errorf("Channel() = %q, want %q", got, tc.wantChannel)
			}
			if tc.wantFeed != "" && cfg.Updates.Feed != tc.wantFeed {
				t.Errorf("Updates.Feed = %q, want %q", cfg.Updates.Feed, tc.wantFeed)
			}
		})
	}
}

// TestLoadDoesNotInvokeGit verifies Load performs no Git or network calls even
// when updates.key is set and updates.feed is omitted.
func TestLoadDoesNotInvokeGit(t *testing.T) {
	binDir := t.TempDir()
	marker := filepath.Join(binDir, "git-called")
	fakeGit := filepath.Join(binDir, "git")
	script := "#!/bin/sh\necho called > " + marker + "\nexit 1\n"
	if err := os.WriteFile(fakeGit, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	dir := t.TempDir()
	writeYAML(t, dir, "name: App\nupdates:\n  key: "+testPublicKey(t)+"\n")

	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Channel() != project.ChannelDirect {
		t.Fatalf("Channel() = %q, want %q", cfg.Channel(), project.ChannelDirect)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("Load invoked git, but must make no Git or network calls")
	}
}

func TestLoadValidationErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		yaml string
		want string
	}{
		{"missing name", "version: 1.0.0\n", "name is required"},
		{"both quotes in name", "name: Bob's \"App\"\n", "single and a double quote"},
		{"bad appearance", "name: App\nappearance: sepia\n", "appearance"},
		{"removed window", "name: App\nwindow: {width: 400}\n", "window is set in Go"},
		{"removed dev fps", "name: App\ndev: {fps: true}\n", "fps is gone"},
		{"removed build fps", "name: App\nbuild: {fps: true}\n", "fps is gone"},
		{"moved capabilities", "name: App\ncapabilities: {clipboard: true}\n", "nsgo-tsx's plugin setting"},
		{"moved theme", "name: App\ntheme: theme.json\n", "theme is nsgo-tsx's plugin setting"},
		{"moved tailwind", "name: App\ntailwind: {colors: {brand: '#7c3aed'}}\n", "tailwind is nsgo-tsx's plugin setting"},
		{"moved status bar", "name: App\nstatus_bar: {foreground: light}\n", "status_bar is nsgo-tsx's plugin setting"},
		{"bad github repo", "name: App\nrelease: {github: not-a-repo}\n", "not owner/name"},
		{"bad skip installers", "name: App\nbuild: {skip_installers: [ios]}\n", "unknown desktop system"},
		{"bad build tag", "name: App\nbuild: {tags: ['bad tag']}\n", "build.tags"},
		{"bad target", "name: App\nbuild: {targets: [amiga]}\n", "unknown target"},
		{"bad i18n coverage", "name: App\ni18n: {coverage: strict}\n", "i18n.coverage"},
		{"blank uninstall argument", "name: App\nwindows: { before_uninstall: [--restore, \"\"] }\n", "windows.before_uninstall entry 2 is blank"},
		{"bad url scheme", "name: App\nurl_schemes: [https]\n", "belongs to the system"},
		{"bad app link", "name: App\napp_links: ['https://example.com']\n", "app_links[0]"},
		{"bad cloud container", "name: App\ncloud: {containers: [example.container]}\n", `must start with "iCloud."`},
		{"bad services id", "name: App\napple: {services_id: not a service id}\n", "apple.services_id"},
		{"services id matches bundle id", "name: App\nid: dev.example.app\napple: {services_id: dev.example.app}\n", "must differ from the app's bundle ID"},
		{"bad privacy category", "name: App\napple: {privacy: {accessed_apis: {DiskSpace: [E174.1]}}}\n", "NSPrivacyAccessedAPICategory"},
		{"bad apple minimum", "name: App\napple: {info: {MinimumOSVersion: '12.0'}}\n", "below the runtime minimum"},
		{"bad license rule", "name: App\nlicenses: {unknown: ignore}\n", "licenses.unknown"},
		{"bad launch screen color", "name: App\nlaunch_screen: {background: red}\n", "not a #RRGGBB color"},
		{"bad launch progress color", "name: App\nlaunch_screen: {background: \"#000000\", progress: gold}\n", "launch_screen.progress"},
		{"dark launch progress alone", "name: App\nlaunch_screen: {background: \"#000000\", dark: {progress: \"#FFFFFF\"}}\n", "launch_screen.dark"},
		{"missing launch screen image", "name: App\nlaunch_screen: {image: assets/Launch.png}\n", "launch_screen.image"},
		{"bad web orientation", "name: App\nweb: {orientation: diagonal}\n", "web.orientation"},
		{"bad appimage update", "name: App\nlinux: {appimage_update: ftp://example.com}\n", "linux.appimage_update"},
		{"bad linux package", "name: App\nlinux: {packages: [rpm]}\n", "linux.packages: entry 1"},
		{"linux package twice", "name: App\nlinux: {packages: [deb, deb]}\n", `names "deb" twice`},
		{"blank store data safety", "name: App\nstore: {data_safety: \"   \"}\n", "store.data_safety"},
		{"uppercase package slug", "name: App\npackage: MyApp\n", "package \"MyApp\""},
		{"short package slug", "name: App\npackage: a\n", "package \"a\""},
		{"double hyphen package slug", "name: App\npackage: my--app\n", "package \"my--app\""},
		{"leading hyphen package slug", "name: App\npackage: -app\n", "package \"-app\""},
		{"reserved package slug", "name: App\npackage: apprun\n", "reserved name"},
		{"command collides with package slug", "name: 爱发电\nid: dev.example.foo.nsgo\npackage: aifadian\ncommands: [{name: aifadian, package: ./cmd/cli}]\n", "set package in nsgo.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeYAML(t, dir, tc.yaml)
			_, err := project.Load(dir)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestLoadPackageSlugOverride(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "name: 爱发电\nid: dev.example.foo.nsgo\npackage: aifadian\ncommands: [{name: nsgo, package: ./cmd/cli}]\n")
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.PackageSlug(); got != "aifadian" {
		t.Fatalf("PackageSlug() = %q, want %q", got, "aifadian")
	}
}

func TestLoadResourceAllowlist(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "name: App\nbuild: {allow_resources: [resources/.well-known/, resources/certs/public-ca.pem]}\n")
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"resources/.well-known/", "resources/certs/public-ca.pem"}
	if !slices.Equal(cfg.Build.AllowResources, want) {
		t.Fatalf("allow_resources = %v, want %v", cfg.Build.AllowResources, want)
	}
	for _, path := range []string{"", ".", "..", "/resources/file", "C:/resources/file", `resources\file`, "resources/../file", "resources/./file", "resources//file", "resources/.well-known//", "resources/*.pem", "resources/cert?.pem", "resources/[ab].pem"} {
		t.Run(path, func(t *testing.T) {
			dir := t.TempDir()
			writeYAML(t, dir, "name: App\nbuild: {allow_resources: ['"+path+"']}\n")
			if _, err := project.Load(dir); err == nil || !strings.Contains(err.Error(), "build.allow_resources") {
				t.Fatalf("Load allow_resources entry %q: %v", path, err)
			}
		})
	}
}

func TestLoadAllTargetsAndLaunchColor(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, `name: App
build:
  targets: [all]
launch_screen:
  background: "#14A7CD"
  dark:
    background: "#000000"
`)
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.AllTargets() {
		t.Error("AllTargets() = false, want true")
	}
	if !slices.Contains(cfg.Build.Targets, "web") || !slices.Contains(cfg.Build.Targets, "macos_arm64") {
		t.Errorf("expanded all targets missing expected entries: %v", cfg.Build.Targets)
	}
	if cfg.LaunchScreen == nil || cfg.LaunchScreen.Color() != 0xff14a7cd || cfg.LaunchScreen.Dark.Color() != 0xff000000 {
		t.Errorf("LaunchScreen colors = %#x / %#x", cfg.LaunchScreen.Color(), cfg.LaunchScreen.Dark.Color())
	}
}

func TestLoadRegistries(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, `name: App
registries:
  "@acme": https://nsgo.acme.example/registry.yaml
  "@local": http://127.0.0.1:8080/registry.yaml
  "@team": tools/registry.yaml
`)
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	regs, err := cfg.ParseRegistries()
	if err != nil {
		t.Fatalf("ParseRegistries: %v", err)
	}
	if len(regs) != 3 {
		t.Fatalf("got %d registries, want 3: %+v", len(regs), regs)
	}
	if regs[0].Name != "@acme" || regs[0].URL != "https://nsgo.acme.example/registry.yaml" || regs[0].Path != "" {
		t.Errorf("regs[0] = %+v", regs[0])
	}
	if regs[1].Name != "@local" || regs[1].URL != "http://127.0.0.1:8080/registry.yaml" {
		t.Errorf("regs[1] = %+v", regs[1])
	}
	if want := filepath.Join(dir, "tools", "registry.yaml"); regs[2].Name != "@team" || regs[2].Path != want {
		t.Errorf("regs[2] = %+v, want Path %q", regs[2], want)
	}

	for _, tc := range []struct {
		name string
		yaml string
		want string
	}{
		{"reserved nsgo", "name: App\nregistries:\n  \"@nsgo\": https://example.com/r.yaml\n", "reserved"},
		{"missing at", "name: App\nregistries:\n  acme: https://example.com/r.yaml\n", "must start with @"},
		{"non-loopback http", "name: App\nregistries:\n  \"@acme\": http://example.com/r.yaml\n", "https"},
		{"query string", "name: App\nregistries:\n  \"@acme\": https://example.com/r.yaml?a=1\n", "query"},
		{"absolute path", "name: App\nregistries:\n  \"@acme\": /tmp/r.yaml\n", "relative to nsgo.yaml"},
		{"anchor", "name: App\nregistries:\n  \"@acme\": &u https://example.com/r.yaml\n", "anchors are not allowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			writeYAML(t, d, tc.yaml)
			_, err := project.Load(d)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestLoadSubpackages(t *testing.T) {
	for _, section := range []string{"minigame", "miniprogram"} {
		t.Run(section, func(t *testing.T) {
			dir := t.TempDir()
			writeYAML(t, dir, "name: App\n"+section+":\n  subpackages:\n    - {name: shared, resources: [sprites/chars, audio/], preload: true}\n    - {name: chapter-1, resources: ['sprites/monsters/ch1_*', ground/1.jpg]}\n")
			cfg, err := project.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			subs := cfg.MiniGame.Subpackages
			if section == "miniprogram" {
				subs = cfg.MiniProgram.Subpackages
			}
			if len(subs) != 2 || subs[0].Name != "shared" || !subs[0].Preload || subs[1].Preload || !slices.Equal(subs[1].Resources, []string{"sprites/monsters/ch1_*", "ground/1.jpg"}) {
				t.Fatalf("subpackages = %+v", subs)
			}
			for rel, want := range map[string]string{
				"sprites/chars/hero.png":            "shared",
				"audio/theme.m4a":                   "shared",
				"sprites/monsters/ch1_blob.png":     "chapter-1",
				"sprites/monsters/ch1_dir/blob.png": "chapter-1",
				"ground/1.jpg":                      "chapter-1",
				"ground/2.jpg":                      "",
				"sprites/characters.png":            "",
				"audio.txt":                         "",
			} {
				got := ""
				for _, s := range subs {
					if s.Matches(rel) {
						got = s.Name
					}
				}
				if got != want {
					t.Errorf("%s is in %q, want %q", rel, got, want)
				}
			}
		})
	}
}

// TestLoadMiniGameWebGL: minigame.webgl is unset, false or true, and nothing else.
func TestLoadMiniGameWebGL(t *testing.T) {
	for _, tc := range []struct {
		yaml string
		want *bool
	}{
		{"name: App\n", nil},
		{"name: App\nminigame:\n  webgl: false\n", new(false)},
		{"name: App\nminigame:\n  webgl: true\n", new(true)},
	} {
		dir := t.TempDir()
		writeYAML(t, dir, tc.yaml)
		cfg, err := project.Load(dir)
		if err != nil {
			t.Fatalf("%q: %v", tc.yaml, err)
		}
		if got := cfg.MiniGame.WebGL; (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
			t.Errorf("%q: webgl = %v, want %v", tc.yaml, got, tc.want)
		}
	}
	for _, v := range []string{"auto", "2d", "[false]"} {
		dir := t.TempDir()
		writeYAML(t, dir, "name: App\nminigame:\n  webgl: "+v+"\n")
		if _, err := project.Load(dir); err == nil || !strings.Contains(err.Error(), "nsgo.yaml") {
			t.Errorf("webgl: %s: Load error = %v, want a refusal", v, err)
		}
	}
}

func TestLoadSubpackagesRefused(t *testing.T) {
	for _, section := range []string{"minigame", "miniprogram"} {
		t.Run(section, func(t *testing.T) {
			for _, tc := range []struct{ name, subs, want string }{
				{"bad name", "[{name: 'a b', resources: [x]}]", "name \"a b\""},
				{"long name", "[{name: " + strings.Repeat("a", 65) + ", resources: [x]}]", "at most 64"},
				{"reserved", "[{name: nsgo-app, resources: [x]}]", "module's own subpackage"},
				{"repeated", "[{name: Levels, resources: [x]}, {name: levels, resources: [y]}]", "name the same subpackage"},
				{"empty", "[{name: a}]", "resources is empty"},
				{"absolute", "[{name: a, resources: [/x]}]", "path under resources/"},
				{"parent", "[{name: a, resources: [../x]}]", "path under resources/"},
				{"backslash", "[{name: a, resources: ['x\\y']}]", "path under resources/"},
				{"dot", "[{name: a, resources: [.]}]", "path under resources/"},
				{"bad pattern", "[{name: a, resources: ['x[']}]", "not a valid pattern"},
				{"twice", "[{name: a, resources: [x, x/]}]", "twice"},
				{"same path", "[{name: a, resources: [x]}, {name: b, resources: [x]}]", "take the same files"},
				{"nested folder", "[{name: a, resources: [x]}, {name: b, resources: [x/y.png]}]", "take the same files"},
				{"pattern takes a path", "[{name: a, resources: ['lv*']}, {name: b, resources: [lv1/a.png]}]", "take the same files"},
				{"pattern in a folder", "[{name: a, resources: ['lv1/*.png']}, {name: b, resources: [lv1]}]", "take the same files"},
				{"unknown field", "[{name: a, resources: [x], lazy: true}]", "lazy"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					dir := t.TempDir()
					writeYAML(t, dir, "name: App\n"+section+":\n  subpackages: "+tc.subs+"\n")
					err := func() error { _, err := project.Load(dir); return err }()
					if err == nil || !strings.Contains(err.Error(), tc.want) {
						t.Fatalf("Load error = %v, want substring %q", err, tc.want)
					}
					if tc.name != "unknown field" && !strings.Contains(err.Error(), section+".subpackages") {
						t.Errorf("Load error = %v, want key %s.subpackages", err, section)
					}
				})
			}
		})
	}
}

func TestVersionCode(t *testing.T) {
	for _, test := range []struct {
		version string
		want    int
	}{
		{"1.2.3", 10203},
		{"0.1.0", 100},
		{"0.1", 100},
		{"2", 20000},
		{"1.2.3.4", 10203},
		{"dev", 1},
		{"0.0.0", 1},
		{"1.2.-3", 1},
	} {
		if got := project.VersionCode(test.version); got != test.want {
			t.Errorf("VersionCode(%q) = %d, want %d", test.version, got, test.want)
		}
	}
}

func TestLoadWebMetadata(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "assets", "share.jpg")
	if err := os.MkdirAll(filepath.Dir(imgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeYAML(t, dir, `name: My Game
web:
  url: https://example.com/game/
  description: One or two sentences.
  image: assets/share.jpg
  locale: zh_CN
`)
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Web.URL != "https://example.com/game/" {
		t.Errorf("Web.URL = %q, want %q", cfg.Web.URL, "https://example.com/game/")
	}
	if cfg.Web.Description != "One or two sentences." {
		t.Errorf("Web.Description = %q, want %q", cfg.Web.Description, "One or two sentences.")
	}
	if cfg.Web.Image != imgPath {
		t.Errorf("Web.Image = %q, want %q", cfg.Web.Image, imgPath)
	}
	if cfg.Web.Locale != "zh_CN" {
		t.Errorf("Web.Locale = %q, want %q", cfg.Web.Locale, "zh_CN")
	}

	// Missing image file fails Load (and therefore nsgo check), without
	// matching os.ErrNotExist (which callers reserve for a missing nsgo.yaml).
	missingDir := t.TempDir()
	writeYAML(t, missingDir, "name: App\nweb:\n  image: assets/missing.jpg\n")
	if _, err := project.Load(missingDir); err == nil || !strings.Contains(err.Error(), "web.image") || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing image error = %v, want non-ErrNotExist web.image error", err)
	}

	// Directory as web.image fails.
	dirImage := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirImage, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeYAML(t, dirImage, "name: App\nweb:\n  image: assets\n")
	if _, err := project.Load(dirImage); err == nil || !strings.Contains(err.Error(), "web.image") {
		t.Fatalf("directory image error = %v, want web.image error", err)
	}

	// Unsupported extension fails.
	badExtDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badExtDir, "share.svg"), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeYAML(t, badExtDir, "name: App\nweb:\n  image: share.svg\n")
	if _, err := project.Load(badExtDir); err == nil || !strings.Contains(err.Error(), "web.image") {
		t.Fatalf("svg image error = %v, want web.image error", err)
	}

	// Invalid web.url values (relative, non-http, missing host, fragment, whitespace).
	for _, badURL := range []string{
		"/game/",
		"game/",
		"example.com",
		"//example.com/",
		"ftp://example.com/",
		"https://",
		"https://:8080/",
		"https://example.com/#top",
		"https://example.com/my game/",
		`https://example.com\game`,
	} {
		badDir := t.TempDir()
		writeYAML(t, badDir, "name: App\nweb:\n  url: "+badURL+"\n")
		if _, err := project.Load(badDir); err == nil || !strings.Contains(err.Error(), "web.url") {
			t.Errorf("web.url %q: error = %v, want web.url error", badURL, err)
		}
	}

	// Valid http and https URLs pass.
	for _, okURL := range []string{
		"https://example.com",
		"https://example.com/",
		"https://example.com/game/",
		"http://localhost:8080/",
	} {
		okDir := t.TempDir()
		writeYAML(t, okDir, "name: App\nweb:\n  url: "+okURL+"\n")
		if _, err := project.Load(okDir); err != nil {
			t.Errorf("web.url %q: unexpected error %v", okURL, err)
		}
	}

	// Invalid web.locale values fail; valid Open Graph locales pass.
	for _, badLocale := range []string{"en-US", "zh-Hans", "bad locale", "123_45"} {
		badDir := t.TempDir()
		writeYAML(t, badDir, "name: App\nweb:\n  locale: "+badLocale+"\n")
		if _, err := project.Load(badDir); err == nil || !strings.Contains(err.Error(), "web.locale") {
			t.Errorf("web.locale %q: error = %v, want web.locale error", badLocale, err)
		}
	}
	for _, okLocale := range []string{"en", "en_US", "zh_CN", "zh_Hans_CN", "es_419"} {
		okDir := t.TempDir()
		writeYAML(t, okDir, "name: App\nweb:\n  locale: "+okLocale+"\n")
		if _, err := project.Load(okDir); err != nil {
			t.Errorf("web.locale %q: unexpected error %v", okLocale, err)
		}
	}
}

func TestLoadWebOrientation(t *testing.T) {
	for _, want := range []string{"", "any", "portrait", "landscape"} {
		dir := t.TempDir()
		yaml := "name: App\n"
		if want != "" {
			yaml += "web:\n  orientation: " + want + "\n"
		}
		writeYAML(t, dir, yaml)
		cfg, err := project.Load(dir)
		if err != nil {
			t.Fatalf("Load(%q): %v", want, err)
		}
		if cfg.Web.Orientation != want {
			t.Errorf("Web.Orientation = %q, want %q", cfg.Web.Orientation, want)
		}
	}
}

func TestLoadIOSDeclaredAgeRange(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "name: App\nios:\n  declared_age_range: true\n")
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.IOS.DeclaredAgeRange {
		t.Fatal("IOS.DeclaredAgeRange = false, want true")
	}
}

func TestLoadAppleKeychainAccessGroups(t *testing.T) {
	for _, tc := range []struct {
		name, groups, wantErr string
	}{
		{"bare", "[dev.example.shared, dev.example.app]", ""},
		{"placeholder", "['$(AppIdentifierPrefix)dev.example.shared']", ""},
		{"explicit team", "[ABCDE12345.dev.example.shared]", ""},
		{"wildcard migration", "['*']", ""},
		{"placeholder wildcard", "['$(AppIdentifierPrefix)*']", ""},
		{"team wildcard", "['ABCDE12345.*']", ""},
		{"empty entry", "['']", "not a keychain access group"},
		{"whitespace", "['dev.example.a b']", "not a keychain access group"},
		{"embedded wildcard", "['dev.example.*']", "not a keychain access group"},
		{"placeholder plus team wildcard", "['$(AppIdentifierPrefix)ABCDE12345.*']", "not a keychain access group"},
		{"trailing dot", "['dev.example.']", "not a keychain access group"},
		{"empty prefix", "['$(AppIdentifierPrefix)']", "not a keychain access group"},
		{"duplicate", "[dev.example.shared, '$(AppIdentifierPrefix)dev.example.shared']", "listed twice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeYAML(t, dir, "name: App\nid: dev.example.app\napple:\n  keychain_access_groups: "+tc.groups+"\n")
			cfg, err := project.Load(dir)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Load error = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if len(cfg.Apple.KeychainAccessGroups) == 0 {
				t.Fatal("KeychainAccessGroups is empty")
			}
		})
	}
}

func TestAttestConfig(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "name: App\napple:\n  app_attest: production\nandroid:\n  play_integrity_project: 123456789012\n")
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Apple.AppAttest != "production" {
		t.Errorf("Apple.AppAttest = %q, want production", cfg.Apple.AppAttest)
	}
	if cfg.Android.PlayIntegrityProject != 123456789012 {
		t.Errorf("Android.PlayIntegrityProject = %d, want 123456789012", cfg.Android.PlayIntegrityProject)
	}

	devDir := t.TempDir()
	writeYAML(t, devDir, "name: App\napple:\n  app_attest: development\n")
	cfg, err = project.Load(devDir)
	if err != nil {
		t.Fatalf("Load development: %v", err)
	}
	if cfg.Apple.AppAttest != "development" {
		t.Errorf("Apple.AppAttest = %q, want development", cfg.Apple.AppAttest)
	}

	badApple := t.TempDir()
	writeYAML(t, badApple, "name: App\napple:\n  app_attest: staging\n")
	if _, err := project.Load(badApple); err == nil || !strings.Contains(err.Error(), "apple.app_attest") {
		t.Errorf("invalid apple.app_attest err = %v", err)
	}

	badAndroid := t.TempDir()
	writeYAML(t, badAndroid, "name: App\nandroid:\n  play_integrity_project: -5\n")
	if _, err := project.Load(badAndroid); err == nil || !strings.Contains(err.Error(), "android.play_integrity_project") {
		t.Errorf("negative android.play_integrity_project err = %v", err)
	}
}

func TestAndroidPlayGamesServerClientID(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "name: App\nandroid:\n  play_games:\n    server_client_id: '  123-abc.apps.googleusercontent.com  '\n")
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Android.PlayGames.ServerClientID; got != "123-abc.apps.googleusercontent.com" {
		t.Fatalf("ServerClientID = %q, want trimmed value", got)
	}

	badDir := t.TempDir()
	writeYAML(t, badDir, "name: App\nandroid:\n  play_games:\n    server_client_id: 'has spaces'\n")
	if _, err := project.Load(badDir); err == nil || !strings.Contains(err.Error(), "android.play_games.server_client_id") {
		t.Fatalf("Load invalid ServerClientID = %v, want android.play_games.server_client_id error", err)
	}
}

func TestGooglePlayComplianceAcknowledged(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, `name: App
compliance:
  google_play:
    data_safety: true
    acknowledged:
      cleartext-traffic: "Connects to local LAN devices over plain HTTP"
      restricted-read_media_images: "Approved Play Console declaration"
`)
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load valid acknowledged config: %v", err)
	}
	if got := cfg.Compliance.GooglePlay.Acknowledged["cleartext-traffic"]; got != "Connects to local LAN devices over plain HTTP" {
		t.Fatalf("acknowledged[cleartext-traffic] = %q", got)
	}

	for _, tc := range []struct {
		name, yaml, want string
	}{
		{"empty reason", "cleartext-traffic: \"   \"", "needs a reason"},
		{"multiline reason", "cleartext-traffic: \"line1\\nline2\"", "single line"},
		{"invalid rule id", "\"bad rule\": \"reason\"", "invalid rule ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			writeYAML(t, d, "name: App\ncompliance:\n  google_play:\n    acknowledged:\n      "+tc.yaml+"\n")
			if _, err := project.Load(d); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestLoadSteamDepots(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, `name: Game
steam:
  app_id: 480
  depots:
    macos_universal: 481
    windows_x64: 482
    linux_x64: 483
`)
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Steam.AppID != 480 || cfg.Steam.Depots["macos_universal"] != 481 || cfg.Steam.Depots["windows_x64"] != 482 || cfg.Steam.Depots["linux_x64"] != 483 {
		t.Fatalf("Steam = %+v", cfg.Steam)
	}

	for _, tc := range []struct {
		name, yaml, want string
	}{
		{"non-desktop target", "depots: {android_arm64: 481}", "not a desktop target"},
		{"bare os target", "depots: {macos: 481}", "not a desktop target"},
		{"zero depot id", "depots: {linux_x64: 0}", "depot ID must be positive"},
		{"duplicate depot id", "depots: {windows_x64: 481, linux_x64: 481}", "both use depot 481"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			writeYAML(t, d, "name: Game\nsteam:\n  app_id: 480\n  "+tc.yaml+"\n")
			if _, err := project.Load(d); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestLoadAppleTestFlight(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, `name: Orbit
apple:
  testflight:
    groups: [Internal QA, External Beta]
    testers: [alice@example.com]
    file: store/testflight.yaml
    uses_non_exempt_encryption: false
    submit_for_review: true
    notify: false
    feedback_email: beta@example.com
    review:
      contact_first_name: Jane
      contact_last_name: Doe
      contact_email: jane@example.com
      contact_phone: "+1-555-0100"
      notes: Sign in with demo credentials.
      demo_account_required: true
      demo_account_name: reviewer@example.com
`)
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	tf := cfg.Apple.TestFlight
	if !slices.Equal(tf.Groups, []string{"Internal QA", "External Beta"}) {
		t.Errorf("Groups = %v", tf.Groups)
	}
	if !slices.Equal(tf.Testers, []string{"alice@example.com"}) {
		t.Errorf("Testers = %v", tf.Testers)
	}
	if want := filepath.Join(dir, "store", "testflight.yaml"); tf.File != want {
		t.Errorf("File = %q, want %q", tf.File, want)
	}
	if tf.UsesNonExemptEncryption == nil || *tf.UsesNonExemptEncryption {
		t.Errorf("UsesNonExemptEncryption = %v, want false", tf.UsesNonExemptEncryption)
	}
	if tf.SubmitForReview == nil || !*tf.SubmitForReview {
		t.Errorf("SubmitForReview = %v, want true", tf.SubmitForReview)
	}
	if tf.Notify == nil || *tf.Notify {
		t.Errorf("Notify = %v, want false", tf.Notify)
	}
	if tf.FeedbackEmail != "beta@example.com" || tf.Review.ContactEmail != "jane@example.com" {
		t.Errorf("emails = %q, %q", tf.FeedbackEmail, tf.Review.ContactEmail)
	}

	for _, tc := range []struct {
		name, body, want string
	}{
		{"empty group", "groups: ['']", "groups[0]"},
		{"duplicate group", "groups: [QA, qa]", "groups repeats"},
		{"invalid tester", "testers: [not-an-email]", "not a valid email"},
		{"duplicate tester", "testers: [a@example.com, A@EXAMPLE.COM]", "testers repeats"},
		{"bad feedback email", "feedback_email: nope", "feedback_email"},
		{"bad contact email", "review:\n      contact_email: nope", "contact_email"},
		{"password in yaml rejected", "review:\n      demo_account_password: secret", "demo_account_password"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			writeYAML(t, d, "name: Orbit\napple:\n  testflight:\n    "+tc.body+"\n")
			if _, err := project.Load(d); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLoadStoreVitals(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, `name: App
store:
  dir: listings
  vitals:
    crash_rate: 0.02
    anr_rate: 0.01
    max_crashes: 5
    max_regressions: 0
`)
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Store.Vitals.CrashRate == nil || *cfg.Store.Vitals.CrashRate != 0.02 {
		t.Errorf("CrashRate = %v, want 0.02", cfg.Store.Vitals.CrashRate)
	}
	if cfg.Store.Vitals.ANRRate == nil || *cfg.Store.Vitals.ANRRate != 0.01 {
		t.Errorf("ANRRate = %v, want 0.01", cfg.Store.Vitals.ANRRate)
	}
	if cfg.Store.Vitals.MaxCrashes == nil || *cfg.Store.Vitals.MaxCrashes != 5 {
		t.Errorf("MaxCrashes = %v, want 5", cfg.Store.Vitals.MaxCrashes)
	}
	if cfg.Store.Vitals.MaxRegressions == nil || *cfg.Store.Vitals.MaxRegressions != 0 {
		t.Errorf("MaxRegressions = %v, want 0", cfg.Store.Vitals.MaxRegressions)
	}

	for _, tc := range []struct {
		name, yaml, want string
	}{
		{"crash rate >= 1", "crash_rate: 2", "store.vitals.crash_rate"},
		{"crash rate < 0", "crash_rate: -0.01", "store.vitals.crash_rate"},
		{"anr rate == 1", "anr_rate: 1", "store.vitals.anr_rate"},
		{"negative max_crashes", "max_crashes: -1", "store.vitals.max_crashes"},
		{"negative max_regressions", "max_regressions: -1", "store.vitals.max_regressions"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			writeYAML(t, d, "name: App\nstore:\n  vitals:\n    "+tc.yaml+"\n")
			if _, err := project.Load(d); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLoadStoreReleaseConfig(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, `name: App
store:
  dir: store
  app_store:
    app_id: "123456"
    platform: IOS
    submit: true
  google_play:
    track: production
    rollout: 0.25
    release_name: "1.4"
    in_app_update_priority: 3
    changes_not_sent_for_review: true
`)
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Store.AppStore.Platform != "ios" || !cfg.Store.AppStore.Submit || cfg.Store.AppStore.AppID != "123456" {
		t.Fatalf("unexpected AppStore config: %+v", cfg.Store.AppStore)
	}
	if cfg.Store.GooglePlay.Track != "production" || cfg.Store.GooglePlay.Rollout == nil || *cfg.Store.GooglePlay.Rollout != 0.25 || cfg.Store.GooglePlay.InAppUpdatePriority == nil || *cfg.Store.GooglePlay.InAppUpdatePriority != 3 || !cfg.Store.GooglePlay.ChangesNotSentForReview {
		t.Fatalf("unexpected GooglePlay config: %+v", cfg.Store.GooglePlay)
	}

	for _, tc := range []struct{ name, yaml, want string }{
		{"bad platform", "store:\n  app_store:\n    platform: android\n", "store.app_store.platform"},
		{"bad track", "store:\n  google_play:\n    track: prod/1\n", "store.google_play.track"},
		{"rollout zero", "store:\n  google_play:\n    rollout: 0\n", "store.google_play.rollout"},
		{"rollout one", "store:\n  google_play:\n    rollout: 1\n", "store.google_play.rollout"},
		{"priority out of range", "store:\n  google_play:\n    in_app_update_priority: 6\n", "store.google_play.in_app_update_priority"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			writeYAML(t, d, "name: App\n"+tc.yaml)
			if _, err := project.Load(d); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLoadLicenseNotices(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets", "fonts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "THIRD_PARTY_NOTICES.md"), []byte("Custom audio notice.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "fonts", "OFL.txt"), []byte("SIL Open Font License 1.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "escape.txt")); err != nil {
		t.Fatal(err)
	}

	writeYAML(t, dir, `name: Fox Game
licenses:
  notices:
    - path: ./THIRD_PARTY_NOTICES.md
    - name: "Fox model"
      license: CC-BY-4.0
      author: "Tomás"
      source: "https://example.com/fox"
    - name: "Inter font"
      license: OFL-1.1
      path: assets/fonts/OFL.txt
      text: "Subsetted for UI numerals."
`)
	cfg, err := project.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Licenses.Notices) != 3 {
		t.Fatalf("len(Notices) = %d, want 3", len(cfg.Licenses.Notices))
	}
	if cfg.Licenses.Notices[0].Path != "THIRD_PARTY_NOTICES.md" {
		t.Errorf("Notices[0].Path = %q, want THIRD_PARTY_NOTICES.md", cfg.Licenses.Notices[0].Path)
	}
	if got := cfg.Licenses.Notices[1]; got.Name != "Fox model" || got.License != "CC-BY-4.0" || got.Author != "Tomás" || got.Source != "https://example.com/fox" {
		t.Errorf("Notices[1] = %+v", got)
	}
	if got := cfg.Licenses.Notices[2]; got.Name != "Inter font" || got.Path != "assets/fonts/OFL.txt" || got.Text != "Subsetted for UI numerals." {
		t.Errorf("Notices[2] = %+v", got)
	}

	for _, tc := range []struct{ name, yaml, want string }{
		{"empty entry", "licenses:\n  notices:\n    - {}\n", "set path for a notice file"},
		{"missing license", "licenses:\n  notices:\n    - name: Fox\n", "license is required"},
		{"license without name", "licenses:\n  notices:\n    - path: THIRD_PARTY_NOTICES.md\n      license: CC-BY-4.0\n", "name is required"},
		{"missing file", "licenses:\n  notices:\n    - path: missing.md\n", "missing.md"},
		{"directory path", "licenses:\n  notices:\n    - path: assets\n", "is a directory"},
		{"parent traversal", "licenses:\n  notices:\n    - path: ../outside.txt\n", "inside the project"},
		{"absolute path", "licenses:\n  notices:\n    - path: " + outside + "\n", "inside the project"},
		{"backslash path", "licenses:\n  notices:\n    - path: assets\\\\fonts\\\\OFL.txt\n", "inside the project"},
		{"dot path", "licenses:\n  notices:\n    - path: .\n", "inside the project"},
		{"escaping symlink", "licenses:\n  notices:\n    - path: escape.txt\n", "resolves outside the project"},
		{"newline in name", "licenses:\n  notices:\n    - name: \"Fox\\nModel\"\n      license: CC-BY-4.0\n", "line break"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeYAML(t, dir, "name: Fox Game\n"+tc.yaml)
			if _, err := project.Load(dir); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestAndroidIconBackgroundColorErrorNamesKey(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "fg.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "icon",
			yaml: "name: Demo\nicon:\n  android:\n    foreground: assets/fg.png\n    background: \"#zz\"\n",
			want: "icon.android.background:",
		},
		{
			name: "dev.icon",
			yaml: "name: Demo\ndev:\n  icon:\n    android:\n      foreground: assets/fg.png\n      background: \"#zz\"\n",
			want: "dev.icon.android.background:",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeYAML(t, dir, tc.yaml)
			_, err := project.Load(dir)
			if err == nil {
				t.Fatalf("Load succeeded, want error containing %q", tc.want)
			}
			if !strings.HasPrefix(err.Error(), "nsgo.yaml: "+tc.want) {
				t.Fatalf("Load error = %q, want prefix %q", err.Error(), "nsgo.yaml: "+tc.want)
			}
		})
	}
}
