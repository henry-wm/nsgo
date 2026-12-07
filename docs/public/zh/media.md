---
title: 音频与语音
description: 播放声音和音频流、输出 PCM、录音、显示正在播放的内容、识别语音和朗读文本。
group: 平台功能
order: 67
---

视频和摄像头见[网页视图、视频与摄像头](web-views.md)。

## 音频

`audio.LoadSound` 把短音效加载到内存中，可以同时播放多次：

```go
audio.LoadSound(cx, audio.Source{URI: "asset:sounds/click.wav"}, func(click *audio.Sound, err error) {
	if err != nil {
		return
	}
	click.Play(audio.Voice{})                                  // center, full volume, normal rate
	click.Play(audio.Voice{Volume: 0.5, Rate: 1.2, Pan: -0.5}) // overlaps, panned left
})
```

- `audio.Voice` 设置每次播放的 `Volume`、`Rate` 和 `Pan`。`Play` 返回一个句柄，用来修改或停止这次播放。
- `audio.NewPlayer` 流式播放长音频，支持 `Play`、`Pause`、`Seek`、`SetVolume`、`SetRate` 和 `SetMuted`。
- Apple 平台、Windows、Android 和 Web 能播放 WAV、AAC 和 MP3；Linux 使用 GStreamer。`cx.Env().CanPlayAudio()` 说明能否播放。
- 浏览器要等用户按下某处后才能出声：先加载，再在按下时播放。

### 带鉴权或可寻址的音源

原生平台可用 `github.com/nsgo-dev/nsgo/audio/stream` 的 `stream.Open`，把返回的 `Input.Source` 传给 `audio.NewPlayer`。传入带 `Headers` 的 HTTP `URI`，或提供每次请求都新打开可寻址读取器的 `OpenReader`。使用读取器时，让 `Name` 带上音频扩展名，并让读取操作响应上下文取消。播放器关闭后关闭输入，也可取消其上下文。Android 需启用 `android.loopback_cleartext: true`。Web 和小程序返回 `stream.ErrUnsupported`。

## 循环播放

`audio.Voice.Loop` 让音效循环。带前奏的音乐，设置 `audio.PlayerOptions.LoopStart` 并调用 `SetLoop(true)`：之后每一遍从那里开始。大多数平台无缝循环。

## 音频定时

`audio.Now(cx)` 是音频时钟。在 `audio.CanSchedule(cx)` 为 true 的平台（Apple 平台、Linux、Web）上，`Voice.StartAt` 在精确的时间开始播放。`audio.OutputLatency` 报告输出延迟。

## 音效限制

默认每个音效最长 5 秒、8 MiB，最多 64 个音效、32 个同时播放。加载前用 `audio.SetSoundLimits` 调高。

## 拉取 PCM 音频

`audio.NewOutput` 播放应用生成的 Float32 采样，比如来自解码器或合成器。它的 `Render` 函数在音频线程上运行：请尽快填满缓冲区，不要阻塞或分配内存。

`audio/sequence` 为同一个 `audio.Output` 准备当前曲目和下一首的立体声 PCM。将 `OutputConfig.Render` 设为 `Mixer.Render`，通过 `Mixer.Set` 选择无缝接续或指定交叉淡化帧数，最长为任一曲目的一半（交叉淡化需要当前曲目已知 `Source.Frames`；为 0 时会退化为无缝接续）。对照 `Track.EnteredFrame`（交叉淡化时落在淡化结束处）和 `Output.Position()` 更新当前曲目；最后一首播完后请暂停输出，以免后续渲染持续计入 underrun。`sequence.WAV` 可从可寻址的 WAV 读取器创建音源，重采样采用无低通滤波的线性插值。

## 选择麦克风

`microphone.Devices()` 列出输入设备，`RecordOptions.Device` 指定从哪个录音。`WatchDevices` 监听设备连接：

```go
stop := microphone.WatchDevices(func() {
	inputs := microphone.Devices()
	cx.Post(func() { setInputs(inputs) })
})
cx.Cleanup(stop)
```

目前只有 macOS 能列出输入设备；其他平台从默认设备录音。

## 正在播放

`cx.SetNowPlaying` 在 macOS 控制中心、Windows 系统媒体控件和 Android 媒体控件中显示当前曲目的标题、封面、进度和速度。用 `cx.OnMediaCommand` 处理应用发布的媒体命令，用 `cx.ClearNowPlaying()` 移除会话。`cx.Env().CanShowNowPlaying()` 报告平台是否支持。

## 语音识别

`cx.StartSpeech` 用系统的识别器把语音转成文字，支持 macOS、iOS、Android、Windows 和部分浏览器。请声明麦克风和语音识别权限。

```go
session, err := cx.StartSpeech(core.SpeechOptions{
	Lang:    "zh-CN",
	Interim: true,
	OnResult: func(text string, final bool) {
		transcript.Set(text)
	},
})
if err == nil {
	defer session.Stop()
}
```

## 朗读文本

`cx.Speak` 朗读文字。新的 `Speak` 或 `cx.StopSpeaking` 会打断它。

```go
cx.Speak("おはようございます", core.Voice{Lang: "ja-JP", Rate: 0.8}, func(stopped bool, err error) {
	speaking.Set(false)
})
```

- `Rate` 和 `Pitch` 的范围是 0.5 到 2。
- `cx.Voices("ja", ...)` 列出已安装的语音。
- `cx.Env().CanSpeak()` 说明平台能否朗读。小程序只有微信能朗读，需要[插件](building/mini-programs.md#须知)。
