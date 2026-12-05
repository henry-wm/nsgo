---
title: 嵌入
description: 把 NSGo 应用放进你自己的 iOS、tvOS、Android、桌面或 Web 应用中。
group: 构建与发布
order: 88
---

嵌入让现有应用一次迁移一个界面到 NSGo。每个视图运行一份独立的应用，有自己的状态。

## 构建可嵌入的应用

可嵌入的应用就是普通应用，用 `-embed` 构建：

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS 和 tvOS 得到 `<Name>.xcframework` 和 `<Name>Resources`，Android 得到 `<Name>.aar`，Web 得到带 `nsgo.json` 的目录。`examples/embed-ios`、`embed-android`、`embed-desktop` 和 `embed-web` 展示了各种宿主。

## iOS 与 tvOS

1. 把 framework 作为静态库添加（不嵌入），把资源目录作为文件夹引用添加。
2. 启动时调用一次 `NSGoStart()`。
3. 显示一个 `NSGoView`：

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
view.dataDirectory = documents.path        // 存储所在的位置
view.localeIdentifier = "de-CH"            // 替换系统语言
view.setFontScale(1.3)
view.overrideUserInterfaceStyle = .dark
view.tokens = ["accent": "#cf222e"]        // 覆盖应用主题
view.handle("time") { _, reply in reply(Date().description, nil) }
view.send("message", ["text": "Hello"])    // cx.OnHostEvent("message", …)
view.onOpenURL = { url in router.open(url) }
view.onError = { message in log(message) }
view.register(component: "host.badge") { context in Badge(context) }
```

- `params`、`dataDirectory` 等启动参数要在视图加入窗口前设置。
- 宿主的隐私清单需要声明 NSGo 使用的 API：`CA92.1`、`C617.1` 和 `35F9.1`（`-dynamic` framework 自带声明）。
- 使用 `base/terminal` 的应用还需要 `GhosttyVT.xcframework`，选择 **Embed & Sign**。

## Android

添加 AAR，并保持原生库解压：

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

在代码或布局中创建 `NsgoView`。每个视图在第一次获得尺寸时启动应用；`stop()` 结束它。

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

把 Activity 的结果转发给每个视图，并在 Activity 中处理配置变化，避免应用重启：

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- 要让视图离开屏幕而应用继续运行，把它连接到 `NsgoEngine`：

```java
NsgoEngine engine = new NsgoEngine(context.getApplicationContext());
app.attachToEngine(engine);
// 移走视图前：
app.detachFromEngine();
// 稍后复用同一个视图：
app.attachToEngine(engine);
// 宿主结束应用时：
engine.destroy();
```

- `setBackgroundVideoPlaybackEnabled(true)` 配合你自己的 `mediaPlayback` 服务，让 `core.Video` 在后台继续播放。
- `setBackgroundAudioPlaybackEnabled(true)` 让 `audio.Player` 脱离窗口后仍可开始和继续播放。由你的 `mediaPlayback` 服务保留同一个视图和引擎。显式调用 `detachFromEngine` 会暂停播放器。
- 要检查 Google Play 更新，添加 `com.google.android.play:app-update:2.1.0` 并保留它的类（[规则](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)）。
- 要使用登录会话，在 Activity 上声明回调 scheme，并把它的链接转发给 `view.openLink`。

## 桌面

Go 宿主把每个视图的 `Handle` 放进自己的窗口：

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
handle := view.Handle() // NSView、GtkWidget 或子窗口
```

## Web

页面把应用挂载到一个元素中，并充当它的宿主：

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
player.hostEvent("message", { text: "来自页面的问候" });
</script>
```

- 没有 `host` 选项时，加载器使用 `web.host` 指定的模块：

```yaml
web:
  host: host.js
```

- `appearance`、`locale` 和 `fontScale` 替代浏览器的设置；播放器的 setter 之后可以修改它们。
- `onProgress` 替换加载进度条。
- 存储属于页面所在的源。应用不会改动页面的历史记录和标题。

## 宿主通道

`core.Host` 是每个宿主都实现的约定。值以 JSON 的方式传递。

- `cx.HostParams()` 读取启动参数。
- `cx.OnHostEvent` 接收宿主发送的事件。
- `cx.CallHost` 调用宿主的处理函数并得到答复；`cx.PostHost` 调用但不需要答复。
- `Host.HandleOpenURL` 先看到 `cx.OpenURL`，并决定系统是否打开它。

## 原生组件

`core.Native` 显示由宿主创建的视图：

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

在 iOS 上用 `register(component:)` 注册，Android 上用 `registerComponent`，桌面上用 `nsgo.Component`。Web 没有原生组件。

## 设置

`tokens` 按角色覆盖主题颜色，比如 `accent`。宿主还设置语言、文字大小、外观和数据目录，并接收错误。panic 只会停止那个视图的应用；新建一个视图即可重启。`-embed` 不生成窗口、菜单或托盘图标：这些属于宿主。
