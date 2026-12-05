# Android engine and view lifetime

This document is the design for issue #12. It is a dependency for Android recording, floating windows and push delivery. The first stage and same-view resync are implemented: `NsgoEngine` owns the process and pipe, and its view can detach and attach again while the app runs on. Batches, images and events name their surface, which only an overlay over other apps uses so far, through the view that first attached ([Android floating windows](android-floating-windows.md#how-android-shows-it)): an engine serves only that view, and a fresh Activity's view cannot show an engine's app yet. Attaching other views and several Activities per process remain goals below.

## Ownership

The completed design will give the Android face two independent owners:

```text
Application or foreground service
                │
          NsgoEngine
       process, pipes, host
          │            │
     NsgoView A    NsgoView B
   Activity surface  another surface
```

`NsgoEngine` owns the Go process, its standard-input and standard-output pipes, the reader and writer threads, the process data and cache directories, and the caches of prepared text and layouts by surface. The completed design also moves the process-wide host channel and the registry of attached surfaces here. It is created with an application context and keeps no `Activity`, `Window`, `View` or other UI object. An application or service calls `destroy` explicitly; an Activity being recreated or finished does not destroy the engine.

`NsgoView` owns one Android surface: its mounted nodes and their drawn text, image decoders, embedded native components, input listeners, insets and window callbacks. In the completed design, it may attach to an engine while its Activity is visible and detaches before the Activity releases it, releasing its native children and UI callbacks while the engine and app graph keep running.

The first stage serves one primary view per engine. The pipe has no way to rebuild a tree in another view, so the engine keeps the view that first attached to it until the process ends and refuses any other: `attachToEngine` throws `IllegalStateException`. Detach now destroys that view's native children and decoded pictures, releases its display-wake assertion and rejects queued tree batches. The engine still answers [numbered text requests](text.md#android-runtime) from its own caches, which keep each surface's density and hold no view or Activity, and the view still answers process commands while the graph commits off screen. Reattach sends the current environment and an attachment generation; Go orders a reset marker immediately before a full mount from the live graph. Components do not run again: signals, node IDs, input values, focus, scroll offsets, zoom, drawings and native component props survive; embedded web pages and players are recreated from their app configuration, so their private navigation or playback position is not restored. Animation values remain in the runtime, and the rebuilt views bind to them again. The engine therefore holds that view, and through it its Activity, until then. A standalone Activity reuses this view if an overlay, background location stream or [active recording](android-recording.md#android-runtime) kept it running through the previous Activity's destruction. When the last of these ends and no Activity has taken the view back, the view stops its engine. The completed design supports several attached views, each with its own surface tree and environment, sharing the same Go process and application state.

## State machines

The engine has these transitions:

```text
New ──start──▶ Running ──last detach──▶ Background
                 │                         │
                 └────destroy──────────────┘
                 │                         │
                 └────process exit──────▶ Failed
```

`Background` means that no surface is attached. It does not promise that Android will keep the process alive. A host that needs work while no Activity is visible must own a foreground service, declare the matching service type and keep its `NsgoEngine` there. The engine does not silently create a service. The first-view reference still retains its Activity; removing that reference is a later stage.

Each view has an attach token and these transitions:

```text
Detached ──attach──▶ Attached ──detach──▶ Detached
```

Attach sends the surface's size, density, insets, appearance, locale and font scale before the first batch. Detach sends a surface-detach command, cancels pending UI work and destroys only that surface's native children. Reattach sends a fresh environment and resize; the Go engine rebuilds or reconciles that tree without resetting process-wide signals, storage or host state.

`destroy` is idempotent. It marks the engine closed, rejects new writes, detaches every surface, closes the pipes, waits for the process and releases the reader and writer resources. A process that exits by itself marks the engine failed and notifies each attached view; it is never restarted implicitly, because a service must decide whether and when to recover it.

In the first stage an engine starts its process once. When the process ends, by `destroy` or by itself, the reader tells the view after the last message, and the view gives back to the system and releases its native children, network callback and decoders. A host learns of a failure from `isAlive`; `attachToEngine` refuses an ended engine, and the host makes a new engine and a new view.

## Protocol changes

Batches, images and events already name a surface for overlays. The primary view now sends `SurfaceDetach` and `SurfaceResync` through `SURFACE`; `SURFACE_RESET` carries its surface ID and 64-bit attachment generation. A generation changes at both attach and detach, so queued batches and stale or duplicate resets cannot cross attachments. Detached mounts retain commands with no node ID in control batches whose root is zero. Java keeps the animation graph and process services alive, but mounts no view deltas before the matching reset. Canvas cache request generations also survive cache clearing, rejecting late decodes.

Other targets retain their native trees while hidden and do not need this Android teardown; the core remount path is available to a backend that loses its native views while keeping its process resources.

The remaining protocol goals are:

- an engine handshake that assigns a protocol version and an engine ID;
- `SurfaceAttach`, carrying a new surface ID and its initial environment;
- a surface ID on every batch, event, image, text reply, folder reply and host call that belongs to a surface;
- an explicit process-level channel for storage, network, host handlers and lifecycle notifications;
- independent attachment and resync of additional views, without relying on the first view's text and service objects.

Messages from Java are serialized by the engine writer. A surface callback never writes to the process directly while holding an Android view lock. Go serializes commits by surface, and a detached surface's queued batches are dropped after its attach token changes.

Process-wide host calls keep their current ordering and timeout. Surface host events carry the surface ID; an application may still choose to route them to one process-wide handler. A service can therefore receive a background event without manufacturing a hidden `NsgoView`.

## Configuration and compatibility

The Java API is deliberately small:

```java
NsgoEngine engine = new NsgoEngine(applicationContext);
NsgoView view = new NsgoView(activity);
view.attachToEngine(engine);
// The view leaves its window, or the host takes it off screen:
view.detachFromEngine();
// Later, the same view again (another view once surfaces land):
view.attachToEngine(engine);
// Application or service shutdown:
engine.destroy();
```

The existing `new NsgoView(activity)` behavior remains a compatibility convenience: it lazily creates a private engine and owns it until `stop` is called. An embedding host that wants a process to outlive an Activity must construct and retain `NsgoEngine`, then use `attachToEngine` and `detachFromEngine`; on a view showing that engine `NsgoView.stop` only detaches it, and `NsgoEngine.destroy` is the shutdown operation for the shared engine.

The first stage takes the launch flags, data directory, host parameters and test configuration from the view that starts the process, as it first gets a size. The planned engine options carry the native library path, launch flags, data and cache directories, host parameters and test configuration. Paths are copied as immutable strings before start. The engine always uses the application context for those directories, while a view uses its current Activity context only for windows, permission results and UI services.

## Foreground services and multiple Activities

An embedding app places the engine in an `Application` or a foreground service, not in an Activity field. The service owns the notification and its Android lifecycle. For API 34 and later, recording adds `FOREGROUND_SERVICE_MICROPHONE` and `foregroundServiceType="microphone"` to the host manifest; playback and other work use the service type their host declares. The runtime does not request permissions or start a service as a side effect of attaching a view.

An embedding host that retains its engine and view for media playback can opt in with `NsgoView.setBackgroundVideoPlaybackEnabled(true)`. Hiding the view skips the video's visibility pause. Removing it from its Android window keeps the surface attached to the Go engine, so the native tree continues to take commits and deliver node events. The player drops its texture surface when Android destroys it and keeps its audio track. A UI-thread handler polls progress independently of a window. Explicit `detachFromEngine` still releases the native tree, and the player is released when its node or engine ends.

The host can also enable `NsgoView.setBackgroundAudioPlaybackEnabled(true)` for `audio.Player`. The same surface keeps receiving player commands and events while the view is out of its window, so an end callback can start a new source. Turning off the opt-in while hidden pauses those players. Explicit `detachFromEngine` still pauses them, and destroying the engine releases them. The embedding host supplies the media playback foreground service and retains the view and engine.

A standalone app can set `android.background_audio: true` and publish Now Playing with a nonzero rate from a visible activity. The runtime starts its `mediaPlayback` foreground service with the session's transport notification. The service keeps the source view and engine when the activity ends. A new activity reuses both. A nonzero rate holds a partial wake lock. Pausing releases the lock and keeps the foreground session available to resume for five minutes. Clearing the publication stops the service immediately. The service does not restart a process the system ended.

The planned runtime will let two Activities attach different surface IDs to the same engine. Their trees share Go signals and storage but have independent size, focus, insets, navigation and embedded native children. If an app needs two Activities to show one logical tree, it chooses one surface and hands the other Activity a new view attached to that surface; the engine never guesses which Activity is current.

## Delivery stages

1. Move process, pipe and text cache ownership into `NsgoEngine`, add attach and detach for one view, and keep the old single-view API working. This stage is implemented; an engine answers text for each surface by itself, serves the one view that first attached to it and refuses other views and restarts.
2. Add surface IDs and attach/detach/resync messages to the Java and Go protocols. Same-view detach/resync, attachment-generation tests, physical-device widget release and process-level text ownership are implemented; additional view attachment remains.
3. Allow several attached views and add an Android embedding example with an Activity that is recreated while a foreground service keeps the engine.
4. Build recording, floating windows and push delivery on the process-level runtime and verify permission, service and shutdown behavior on Android.

The acceptance gate for this design is a test that destroys and recreates an Activity without losing a signal, a second test that attaches two surfaces to one process, and a service test that calls `destroy` exactly once. Device verification must also show that a detached view releases its native children while the Go process remains alive.

The native regression `TestDetachedViewReleasesWidgetsAndResyncsItsLiveGraph` runs in Android CI. On a Pixel, the original runtime retained five widgets after detach; the revised runtime released all widgets, restored current input, focus, drawings and wake requests through three cycles, and kept one root render and the same Go PID. This does not satisfy the Activity recreation or two-surface gates above.
