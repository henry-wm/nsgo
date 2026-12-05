---
title: nsgo.yaml
description: 每次构建都读取的项目文件：目标、参数与标签、最低版本、图标和启动画面。
group: 构建与发布
order: 81
---

## 最小的文件

```yaml
name: Hello
id: dev.example.hello
version: 0.1.0
icon:
  png: assets/Icon.png
build:
  targets: [macos, windows, linux, ios, android_arm64, web]
```

`nsgo` 拒绝未知的键，所以拼写错误会报错。`apple.info` 这样的自由映射保持开放。Go 工具可以用 `github.com/nsgo-dev/nsgo/project` 的 `project.Load(dir)` 读取这个文件。

## 目标

只写系统名表示它的所有架构：`windows` 是 `windows_arm64` 和 `windows_x64`；`android` 是 `android_arm64`，因为 x86_64 需要 NDK。`macos_universal` 把两种 macOS 架构合成一个应用。`targets` 包的 `targets.Names()` 和 `targets.Expand` 给工具提供同一张表。

## 参数、标签与链接器参数

- `build.tags`：每次构建、测试和检查都使用的 Go 构建标签。
- `build.release_tags`：`nsgo build -release` 和商店构建额外使用的标签。
- `build.ldflags`：你的链接器参数，比如 `-X main.releaseDate=2026-11-17`。命令行上的 `-ldflags` 会追加到其后。

`-h` 列出所有命令行参数。每个构建也接受 NSGo 的[运行时参数](../debugging.md#所有构建都接受的参数)。

## 最低系统版本

下限是 macOS 13.0、iOS 15.0、tvOS 17.0 和 watchOS 26.0。用 `apple.info.LSMinimumSystemVersion`（macOS）或 `apple.info.MinimumOSVersion`（iOS、tvOS、watchOS）提高，写成带引号的字符串，比如 `"18.0"`。

## 图标

- `icon.png` 覆盖没有单独图标的所有目标。
- `icon.apple` 接受 Icon Composer 的 `.icon`（Xcode 26）或 `.icns`。
- `icon.windows` 和 `icon.linux` 接受正方形 PNG。
- `icon.tvos` 接受 `.brandassets` 或宽幅图片；`icon.watchos` 接受适合圆形的 `.icon` 或正方形 PNG。
- `icon.android.foreground` 和 `background` 组成自适应图标：432 px 的图层，标志放在中央 264 px 内。`monochrome` 是 Android 13 着色用的形状。

默认会使用 `assets/IconWindows.png`、`assets/AppIconTV.*` 等文件。`dev.icon` 为开发构建设置单独的图标。

## 启动画面

背景色、居中的 PNG 或两者都有，支持 iOS、Android 12+ 和 Web：

```yaml
launch_screen:
  background: "#F5F1EA"
  image: assets/Launch.png
  progress: "#C2410C"
  dark:
    background: "#201C26"
    image: assets/LaunchDark.png
    progress: "#F2C14E"
```

在 Web 上，它在应用下载时显示，进度条颜色为 `progress`。

## Android 上的明文 HTTP

`android.uses_cleartext_traffic: true` 允许向任何主机发送明文 HTTP；`android.loopback_cleartext: true` 只允许 `localhost`，比如应用自己提供的视频。

## Android 原生类

列出用 D8 `--min-api 28` 预编译的类，就能在 `core.Native` 中使用自定义 Android View（[原生代码](../native-code.md#android)）：

```yaml
android:
  classes: [java/BadgeView.jar, java/Helpers.dex]
```

## 所有键

```yaml
name: Hello
id: dev.example.hello   # 应用的 ID；省略时为 dev.nsgo. 加上 name 中的字母和数字
version: 0.1.0
build_number: 1         # CFBundleVersion 和 Android 的 versionCode；省略时由 version 推出
# copyright: © 2026 Example  # Windows 可执行文件的详细信息和安装程序，以及 macOS 的“关于”面板
# appearance: dark      # 无论系统设置如何，都使用 light 或 dark
# i18n: { dir: locales, source: en, coverage: warn }  # coverage: off 关闭依赖文案的翻译覆盖率警告
icon:
  apple: assets/AppIcon.icon  # macOS、iOS 和 watchOS，或仅用于 macOS 的 .icns
  windows: assets/IconWindows.png  # 可选的 Windows 图标
  linux: assets/IconLinux.png      # 可选的 Linux 图标
  png: assets/Icon.png        # 其他所有目标
  tvos: assets/AppIconTV.brandassets  # Apple TV 的分层图标和顶部横幅，或一张宽图
  watchos: assets/AppIconWatch.icon   # Apple Watch 自己的图标，按圆形绘制，或一张方图
  android:
    png: assets/IconAndroid.png  # 可选位图，也可不配置自适应层
    foreground: assets/IconForeground.png  # Android 自适应图标：432 像素，标志放在中央 264 像素内
    background: "#1F1F1F"                 # 颜色或方形 PNG
    monochrome: assets/IconMonochrome.png  # 可选：Android 13 主题图标着色的形状
dev:
  target: native        # native、web、ios、ios_simulator、tvos、tvos_simulator、watchos、watchos_simulator、android、harmonyos、miniprogram_<平台> 或 minigame_<平台>
  hot_reload: true      # false 时只构建一次，不监听文件
  # icon: { png: assets/Icon-dev.png }  # 在 dev 构建中替换 icon 的文件；默认取 assets/*-dev.*
build:
  output: dist
  tags: []              # 应用每次构建、测试和检查都使用的 Go 构建标签，例如 timetzdata
  release_tags: [release]  # 发布构建额外使用的 Go 构建标签
  ldflags: []           # 应用自己的链接器参数，例如 -X main.releaseDate=2026-11-17
  open: false           # true 时构建后打开输出目录
  installers: true      # false 时不生成磁盘映像、Windows 安装程序和 Linux 软件包
  # skip_installers: [macos]  # 不生成所列桌面系统的安装程序
  jobs: 0               # 同时构建的目标数；0 为 CPU 数的一半，1 为逐个构建
  targets: [macos_arm64, macos_x64, windows_arm64, windows_x64, linux_arm64, linux_x64, ios, ios_simulator, tvos, tvos_simulator, watchos, watchos_simulator, android_arm64, web]
# apple: { sign_in_with_apple: true }  # 「通过 Apple 登录」的授权，用于 iOS、tvOS 和 Mac App Store 构建
# apple: { purchases: true }  # App 内购买所经由的 StoreKit 库，放进 macOS、iOS 和 tvOS 包
# apple: { privacy: { accessed_apis: { NSPrivacyAccessedAPICategoryDiskSpace: [E174.1] }, tracking: false } }  # 向 PrivacyInfo.xcprivacy 添加应用使用的 API 和跟踪声明
# apple: { requires_full_screen: false }  # 让 iPad 在分屏、侧拉和台前调度中运行 App，支持全部四种方向
# apple: { orientations: [portrait, landscape_left] }  # 全屏 App 在 iPad 上支持的方向
# apple: { multiple_scenes: true }  # 允许在 iPad 上打开 App 的多个窗口，每个窗口显示主视图并有各自的状态
# apple: { info: { UIBackgroundModes: [audio] } }  # iOS 画中画的后台播放模式
# android: { permissions: [REQUEST_INSTALL_PACKAGES] }  # 运行时所需之外的清单权限
# android: { recording: true }  # microphone.RecordWAV 录音所用的麦克风服务，连同 RECORD_AUDIO、前台服务权限和 POST_NOTIFICATIONS；从 Android 13 起 RecordWAV 会一并申请后者以显示录音通知，用户拒绝时照常录音
# android: { background_downloads: true }  # cx.Download 使用的 dataSync 前台服务
# android: { background_audio: true }      # 正在播放功能使用的 mediaPlayback 前台服务
# android: { data_sync: true }  # mobile.StartDataSync 使用的通用 dataSync 前台服务
# android: { background_motion: true }  # 显式启用限时运动 shortService，流还需通知标题
# android: { loopback_cleartext: true }  # 允许 APK 和 App Bundle 通过明文 HTTP 访问回环地址
# windows: { command_line: true }  # 添加 <name>.com 控制台伴侣，把参数和标准流转给 <name>.exe；store 构建不含
# windows: { publisher: Example Ltd }  # Windows 可执行文件的详细信息、安装程序和卸载项显示的发布者；省略时为 windows.store.publisher_name
# linux: { maintainer: "Jane Doe <jane@example.com>" }  # Linux 软件包的维护者，省略时为应用名
# linux: { categories: [Office, Dictionary] }  # 应用桌面入口的 freedesktop 菜单分类，至少有一个 Office、Utility、Game 这样的主分类，否则菜单把它归到“其他”；自定义分类以 X- 开头
# linux: { depends: { deb: [gstreamer1.0-plugins-good], arch: [gst-plugins-good] }, recommends: { deb: [gstreamer1.0-libav], arch: ["gst-libav: H.264 and AAC video"] } }  # .deb 和 Arch 软件包在 GTK 4 和 WebKitGTK 6 之外还依赖和推荐的包，按 dpkg 或 pacman 的写法填写
# release: { github: me/hello }  # 安装脚本和自动更新从其 Releases 安装的 GitHub 仓库，省略时取 Git 远程 origin 的；tag_prefix 默认为 v
# updates: { key: <公钥> }  # 应用按平台和渠道更新的方式，见“自动更新”
# store: { dir: store }     # 商店列表目录（按语言存放的 YAML 和 Markdown）
# registries: { "@acme": https://nsgo.acme.example/registry.yaml, "@team": tools/registry.yaml }  # 供 nsgo add @名称/条目 使用的自定义注册表
# plugins: { github.com/nsgo-dev/nsgo-tsx/cmd/nsgo-tsx: { limits: default } }  # go.mod 声明的、加入 build、dev、check 和 test 的工具及其设置：见“插件”
# miniprogram: { appid: { wechat: wx0123456789abcdef, alipay: "2021000000000000" }, custom_navigation: false }  # 小程序的设置
# minigame: { appid: { wechat: wx0123456789abcdef }, orientation: landscape, ios_high_performance: false, webgl: false, subpackages: [{ name: levels, resources: [levels], preload: false }] }  # 小游戏的设置
```
