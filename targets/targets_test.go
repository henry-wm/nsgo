package targets

import (
	"slices"
	"testing"
)

// Expand replaces the groups with the targets they mean and refuses a name the tool does not know (#2259).
func TestExpand(t *testing.T) {
	for _, tc := range []struct {
		in   []string
		want []string
	}{
		{[]string{"all"}, GoAndXcode()},
		{[]string{"tui"}, []string{"tui_macos_arm64", "tui_macos_x64", "tui_windows_arm64", "tui_windows_x64", "tui_linux_arm64", "tui_linux_x64"}},
		{[]string{"miniprogram"}, []string{"miniprogram_wechat", "miniprogram_qq", "miniprogram_alipay", "miniprogram_douyin"}},
		{[]string{"minigame"}, []string{"minigame_wechat", "minigame_douyin"}},
		{[]string{"windows"}, []string{"windows_arm64", "windows_x64"}},
		{[]string{"android"}, []string{"android_arm64"}},
		{[]string{"macos"}, []string{"macos_arm64", "macos_x64"}},
		{[]string{"linux"}, []string{"linux_arm64", "linux_x64"}},
		{[]string{"web", "web"}, []string{"web"}},
	} {
		got, err := Expand(tc.in)
		if err != nil {
			t.Fatalf("Expand(%v) = %v", tc.in, err)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("Expand(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	if _, err := Expand([]string{"nonesuch"}); err == nil {
		t.Fatal("Expand accepted a name the tool does not know")
	}
	for _, target := range GoAndXcode() {
		if target == "minigame_wechat" || target == "minigame_douyin" {
			t.Fatalf("all holds %s; mini games fit only some apps", target)
		}
	}
	names := Names()
	names[0] = "changed"
	if Names()[0] == "changed" {
		t.Fatal("Names returned the table itself")
	}
}

func TestMiniGameLimits(t *testing.T) {
	want := map[string]MiniGamePackageLimits{
		"wechat":          {Main: 4 << 20, Total: 30 << 20, Subpackage: 0},
		"minigame_wechat": {Main: 4 << 20, Total: 30 << 20, Subpackage: 0},
		"douyin":          {Main: 4 << 20, Total: 20 << 20, Subpackage: 20 << 20},
		"minigame_douyin": {Main: 4 << 20, Total: 20 << 20, Subpackage: 20 << 20},
	}
	for name, expected := range want {
		got, ok := MiniGameLimits(name)
		if !ok {
			t.Fatalf("MiniGameLimits(%q) reported ok=false, want true", name)
		}
		if got != expected {
			t.Errorf("MiniGameLimits(%q) = %+v, want %+v", name, got, expected)
		}
	}
	if got, ok := MiniGameLimits("unknown"); ok || got != (MiniGamePackageLimits{}) {
		t.Errorf("MiniGameLimits(%q) = %+v, %v; want zero, false", "unknown", got, ok)
	}
	expanded, err := Expand([]string{MiniGame})
	if err != nil {
		t.Fatalf("Expand(%q): %v", MiniGame, err)
	}
	for _, target := range expanded {
		if _, ok := MiniGameLimits(target); !ok {
			t.Errorf("mini game target %q has no MiniGameLimits entry", target)
		}
	}
}
