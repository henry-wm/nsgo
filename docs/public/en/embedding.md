---
title: Embedding
description: Put an NSGo app inside an iOS, tvOS, Android, desktop or web app of your own.
group: Build and release
order: 88
---

Embedding lets an existing app move over to NSGo one screen at a time. Each view runs its own copy of the app, with its own state.

## Build an embeddable app

An embeddable app is a normal app, built with `-embed`:

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS and tvOS get `<Name>.xcframework` and `<Name>Resources`, Android an `<Name>.aar`, and the web a folder with `nsgo.json`. `examples/embed-ios`, `embed-android`, `embed-desktop` and `embed-web` show each host.

## iOS and tvOS

1. Add the framework as a static library (not embedded) and the resources folder as a folder reference.
2. Call `NSGoStart()` once at launch.
3. Show an `NSGoView`:

```swift
import Embedded
import UIKit

@main
final class AppDelegate: UIResponder, UIApplicationDelegate {
	func application(_ app: UIApplication, didFinishLaunchingWithOptions: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {
		NSGoStart()
		return true
	}
}

let view = NSGoView(frame: .zero)
view.params = ["user": "Ada"]              // cx.HostParams()
view.dataDirectory = documents.path        // where storage lives
view.localeIdentifier = "de-CH"            // in place of the system's
view.setFontScale(1.3)
view.overrideUserInterfaceStyle = .dark
view.tokens = ["accent": "#cf222e"]        // over the app's theme
view.handle("time") { _, reply in reply(Date().description, nil) }
view.send("message", ["text": "Hello"])    // cx.OnHostEvent("message", …)
view.onOpenURL = { url in router.open(url) }
view.onError = { message in log(message) }
view.register(component: "host.badge") { context in Badge(context) }
```

- Set launch values, such as `params` and `dataDirectory`, before the view is in a window.
- The host's privacy manifest declares the APIs NSGo uses: `CA92.1`, `C617.1` and `35F9.1` (a `-dynamic` framework carries its own).
- An app using `base/terminal` also needs `GhosttyVT.xcframework`, with **Embed & Sign**.

## Android

Add the AAR and keep native libraries extracted:

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

Make `NsgoView`s in code or layouts. Each starts the app as it first gets a size; `stop()` ends it.

```java
NsgoView app = new NsgoView(context);
app.setParams(Map.of("user", "Ada"));
app.setStorageDirectory(dir);
app.setLocale(Locale.forLanguageTag("de-CH"));
app.setFontScale(1.3f);
app.setAppearance(NsgoView.APPEARANCE_DARK);
app.setTokens(Map.of("accent", "#cf222e"), null);
app.handle("time", (data, reply) -> reply.resolve(now()));
app.handle("tapped", (data, reply) -> status.setText("tapped " + ((Map<?, ?>) data).get("count")));
app.setOpenUrlHandler(url -> router.open(url));
app.setErrorListener(message -> log(message));
app.registerComponent("host.badge", Badge::new);
```

Forward activity results to every view, and handle configuration changes in the activity so apps do not restart:

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- To take the view off screen but keep the app running, attach it to an `NsgoEngine`:

```java
NsgoEngine engine = new NsgoEngine(context.getApplicationContext());
app.attachToEngine(engine);
// Before taking the view off screen:
app.detachFromEngine();
// Reuse the same view later:
app.attachToEngine(engine);
// When the host ends the app:
engine.destroy();
```

- `setBackgroundVideoPlaybackEnabled(true)` keeps `core.Video` playing in the background, with your own `mediaPlayback` service.
- `setBackgroundAudioPlaybackEnabled(true)` lets `audio.Player` start and continue playing out of its window. Retain the same view and engine in your `mediaPlayback` service. Explicit `detachFromEngine` pauses the players.
- For Google Play update checks, add `com.google.android.play:app-update:2.1.0` and keep its classes ([rules](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)).
- For sign-in sessions, declare the callback scheme on the activity and forward its links to `view.openLink`.

## Desktop

A Go host puts each view's `Handle` in its own window:

```go
channel := core.NewHost()
channel.SetParams(map[string]any{"user": "Ada"})
channel.Handle("time", func(c *core.HostCall) { c.Resolve(time.Now().Format("15:04:05")) })
channel.HandleOpenURL(func(url string, answer func(bool)) {
	answer(strings.HasPrefix(url, "https://example.com/orders/"))
})

view := nsgo.NewView(app.Root, nsgo.HostChannel(channel), nsgo.DataDir(dataDir))
defer view.Close()

view.SetTokens(core.Tokens{Values: map[string]string{"accent": "#cf222e"}})
view.SetLocale("de-CH")
view.SetFontScale(1.3)
view.SetAppearance(core.AppearanceDark)
handle := view.Handle() // an NSView, GtkWidget or child window
```

## Web

A page mounts the app in an element and acts as its host:

```html
<div id="app"></div>
<script type="module">
const url = new URL("./Embedded-0.1.0-web/nsgo.json", location.href);
const config = await (await fetch(url)).json();
const { mount } = await import(new URL(config.loader, url));

const player = await mount(document.getElementById("app"), url.href, {
	config,
	params: { user: "Ada" },
	host: {
		call(name) {
			if (name === "time") return new Date().toLocaleTimeString();
			throw new Error(`no host function ${name}`);
		},
		post(name, data) { console.log(name, data); },
		openURL(url) { return url.startsWith("https://example.com/orders/"); },
	},
});
player.hostEvent("message", { text: "Hello from the page" });
</script>
```

- Without a `host` option, the loader uses the module `web.host` names:

```yaml
web:
  host: host.js
```

- `appearance`, `locale` and `fontScale` replace the browser's; the player's setters change them later.
- `onProgress` replaces the loading bar.
- Storage belongs to the page's origin. The app leaves the page's history and title alone.

## The host channel

`core.Host` is the contract every host implements. Values cross as JSON.

- `cx.HostParams()` reads launch parameters.
- `cx.OnHostEvent` hears events the host sends.
- `cx.CallHost` calls a host handler and gets its answer; `cx.PostHost` calls without one.
- `Host.HandleOpenURL` sees `cx.OpenURL` first and decides whether the system opens it.

## Native components

`core.Native` shows a view the host makes:

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

Register it with `register(component:)` on iOS, `registerComponent` on Android or `nsgo.Component` on desktop. The web has none.

## Settings

`tokens` overrides theme colors by role, such as `accent`. The host also sets the language, text size, appearance and data folder, and hears errors. A panic stops only that view's app; make a new view to restart it. `-embed` builds no windows, menus or tray icons: those are the host's.
