package dev.oneo.nsgo;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.media.MediaMetadata;
import android.media.session.MediaSession;
import android.media.session.PlaybackState;
import android.os.Build;
import android.os.Handler;
import android.util.Log;
import android.view.KeyEvent;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.IOException;
import java.util.concurrent.Executor;

/**
 * Publishes the app's Now Playing metadata and playback state through an
 * Android MediaSession and forwards transport commands back to Go. All
 * session mutations run on the UI thread; artwork decoding runs on the
 * shared image decoder executor.
 */
final class NowPlaying {
    private static final String TAG = "nsgo";
    private static final String CHANNEL_ID = "nsgo.nowplaying";
    static final int NOTIFICATION_ID = 0x6e70;
    private static final String ACTION_COMMAND = "dev.oneo.nsgo.NOW_PLAYING_COMMAND";
    private static final String EXTRA_KIND = "kind";

    interface Writer {
        void write(int kind, byte[] payload);
    }

    private final Context context;
    private final NsgoView owner;
    private final boolean backgroundPlayback;
    private final Handler ui;
    private final Executor decoder;
    private final Writer writer;

    private MediaSession session;
    private BroadcastReceiver receiver;
    private boolean active;
    private int revision;
    private int artworkGen;
    private String title = "";
    private String artist = "";
    private String album = "";
    private long durationMs;
    private long positionMs;
    private float rate;
    private boolean live;
    private boolean handlesCommands;
    private int commandsMask;
    private Bitmap artwork;

    NowPlaying(NsgoView owner, Handler ui, Executor decoder, Writer writer) {
        this.owner = owner;
        this.context = owner.getContext().getApplicationContext();
        this.backgroundPlayback = PlaybackService.declared(context);
        this.ui = ui;
        this.decoder = decoder;
        this.writer = writer;
    }

    /** Handles an EXT_NOW_PLAYING payload (after the extended kind byte) on the UI thread. */
    void handle(byte[] payload) {
        DataInputStream in = new DataInputStream(new ByteArrayInputStream(payload));
        try {
            int op = in.readUnsignedByte();
            switch (op) {
                case Protocol.NOW_PLAYING_CLEAR:
                    clear();
                    break;
                case Protocol.NOW_PLAYING_PUBLISH:
                    publish(in);
                    break;
                case Protocol.NOW_PLAYING_ARTWORK:
                    applyArtwork(in);
                    break;
                default:
                    Log.w(TAG, "unknown now playing op " + op);
            }
        } catch (IOException e) {
            Log.w(TAG, "invalid now playing message", e);
        }
    }

    private void publish(DataInputStream in) throws IOException {
        int nextRevision = in.readInt();
        int nextArtworkGen = in.readInt();
        String nextTitle = Protocol.readString(in);
        String nextArtist = Protocol.readString(in);
        String nextAlbum = Protocol.readString(in);
        long nextDurationMs = in.readLong();
        long nextPositionMs = in.readLong();
        float nextRate = in.readFloat();
        int flags = in.readUnsignedByte();
        boolean nextLive = Protocol.flag(flags, 0);
        boolean nextHandles = Protocol.flag(flags, 1);
        boolean keepArtwork = Protocol.flag(flags, 2);
        int nextCommandsMask = in.readInt();

        if (!keepArtwork) {
            artwork = null;
        }
        active = true;
        revision = nextRevision;
        artworkGen = nextArtworkGen;
        title = nextTitle;
        artist = nextArtist;
        album = nextAlbum;
        durationMs = nextDurationMs;
        positionMs = nextPositionMs;
        rate = nextRate;
        live = nextLive;
        handlesCommands = nextHandles;
        commandsMask = nextCommandsMask;

        ensureSession();
        session.setActive(true);
        updateMetadata();
        updatePlaybackState();
        updateNotification();
    }

    private void applyArtwork(DataInputStream in) throws IOException {
        int gen = in.readInt();
        byte[] data = Protocol.readBytes(in);
        if (!active || gen != artworkGen || data.length == 0) return;
        decoder.execute(() -> {
            Bitmap decoded = null;
            try {
                decoded = BitmapFactory.decodeByteArray(data, 0, data.length);
            } catch (RuntimeException | OutOfMemoryError e) {
                Log.w(TAG, "now playing artwork decode failed", e);
            }
            if (decoded == null) return;
            final Bitmap bitmap = decoded;
            ui.post(() -> {
                if (!active || gen != artworkGen || session == null) return;
                artwork = bitmap;
                updateMetadata();
                updateNotification();
            });
        });
    }

    private void clear() {
        if (backgroundPlayback) PlaybackService.stop(owner);
        active = false;
        revision = 0;
        artworkGen++;
        handlesCommands = false;
        commandsMask = 0;
        artwork = null;
        if (session != null) {
            session.setPlaybackState(new PlaybackState.Builder()
                    .setActions(0L)
                    .setState(PlaybackState.STATE_STOPPED, PlaybackState.PLAYBACK_POSITION_UNKNOWN, 0f)
                    .build());
            session.setMetadata(null);
            session.setActive(false);
            session.release();
            session = null;
        }
        cancelNotification();
        unregisterReceiver();
    }

    void release() {
        clear();
    }

    @SuppressWarnings("deprecation")
    private void ensureSession() {
        if (session != null) return;
        session = new MediaSession(context, "NSGoNowPlaying");
        session.setFlags(MediaSession.FLAG_HANDLES_MEDIA_BUTTONS | MediaSession.FLAG_HANDLES_TRANSPORT_CONTROLS);
        session.setCallback(new MediaSession.Callback() {
            @Override
            public boolean onMediaButtonEvent(Intent mediaButtonIntent) {
                KeyEvent event = mediaButtonKeyEvent(mediaButtonIntent);
                if (event != null && event.getAction() == KeyEvent.ACTION_DOWN && event.getRepeatCount() == 0) {
                    int code = event.getKeyCode();
                    if ((code == KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE || code == KeyEvent.KEYCODE_HEADSETHOOK)
                            && handlesCommands && allows(Protocol.MEDIA_TOGGLE_PLAY_PAUSE)) {
                        dispatchCommand(Protocol.MEDIA_TOGGLE_PLAY_PAUSE, 0L);
                        return true;
                    }
                }
                return super.onMediaButtonEvent(mediaButtonIntent);
            }

            @Override
            public void onPlay() {
                if (allows(Protocol.MEDIA_PLAY)) dispatchCommand(Protocol.MEDIA_PLAY, 0L);
                else if (allows(Protocol.MEDIA_TOGGLE_PLAY_PAUSE)) dispatchCommand(Protocol.MEDIA_TOGGLE_PLAY_PAUSE, 0L);
            }

            @Override
            public void onPause() {
                if (allows(Protocol.MEDIA_PAUSE)) dispatchCommand(Protocol.MEDIA_PAUSE, 0L);
                else if (allows(Protocol.MEDIA_TOGGLE_PLAY_PAUSE)) dispatchCommand(Protocol.MEDIA_TOGGLE_PLAY_PAUSE, 0L);
            }

            @Override
            public void onStop() {
                dispatchCommand(Protocol.MEDIA_STOP, 0L);
            }

            @Override
            public void onSkipToNext() {
                dispatchCommand(Protocol.MEDIA_NEXT, 0L);
            }

            @Override
            public void onSkipToPrevious() {
                dispatchCommand(Protocol.MEDIA_PREVIOUS, 0L);
            }

            @Override
            public void onSeekTo(long pos) {
                if (pos >= 0L) dispatchCommand(Protocol.MEDIA_SEEK, pos);
            }

            @Override
            public void onFastForward() {
                dispatchCommand(Protocol.MEDIA_SKIP_FORWARD, 0L);
            }

            @Override
            public void onRewind() {
                dispatchCommand(Protocol.MEDIA_SKIP_BACKWARD, 0L);
            }
        }, ui);
        registerReceiver();
    }

    @SuppressWarnings("deprecation")
    private static KeyEvent mediaButtonKeyEvent(Intent intent) {
        if (intent == null) return null;
        if (Build.VERSION.SDK_INT >= 33) {
            return intent.getParcelableExtra(Intent.EXTRA_KEY_EVENT, KeyEvent.class);
        }
        return intent.getParcelableExtra(Intent.EXTRA_KEY_EVENT);
    }

    private void updateMetadata() {
        if (session == null) return;
        MediaMetadata.Builder builder = new MediaMetadata.Builder();
        if (!title.isEmpty()) builder.putString(MediaMetadata.METADATA_KEY_TITLE, title);
        if (!artist.isEmpty()) builder.putString(MediaMetadata.METADATA_KEY_ARTIST, artist);
        if (!album.isEmpty()) builder.putString(MediaMetadata.METADATA_KEY_ALBUM, album);
        builder.putLong(MediaMetadata.METADATA_KEY_DURATION, live ? -1L : durationMs);
        if (artwork != null) {
            builder.putBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART, artwork);
            builder.putBitmap(MediaMetadata.METADATA_KEY_ART, artwork);
        }
        session.setMetadata(builder.build());
    }

    private void updatePlaybackState() {
        if (session == null) return;
        int state = rate != 0f ? PlaybackState.STATE_PLAYING : PlaybackState.STATE_PAUSED;
        long actions = handlesCommands ? actionsForMask(commandsMask) : 0L;
        session.setPlaybackState(new PlaybackState.Builder()
                .setActions(actions)
                .setState(state, positionMs, rate)
                .build());
    }

    private void registerReceiver() {
        if (receiver != null) return;
        receiver = new BroadcastReceiver() {
            @Override
            public void onReceive(Context ctx, Intent intent) {
                if (intent == null || !ACTION_COMMAND.equals(intent.getAction())) return;
                int kind = intent.getIntExtra(EXTRA_KIND, 0);
                if (kind == 0) return;
                if (kind == Protocol.MEDIA_TOGGLE_PLAY_PAUSE && !allows(Protocol.MEDIA_TOGGLE_PLAY_PAUSE)) {
                    kind = rate != 0f ? Protocol.MEDIA_PAUSE : Protocol.MEDIA_PLAY;
                }
                dispatchCommand(kind, 0L);
            }
        };
        IntentFilter filter = new IntentFilter(ACTION_COMMAND);
        if (Build.VERSION.SDK_INT >= 33) {
            context.registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED);
        } else {
            context.registerReceiver(receiver, filter);
        }
    }

    private void unregisterReceiver() {
        if (receiver == null) return;
        try {
            context.unregisterReceiver(receiver);
        } catch (IllegalArgumentException ignored) {
        }
        receiver = null;
    }

    private PendingIntent commandIntent(int kind) {
        Intent intent = new Intent(ACTION_COMMAND)
                .setPackage(context.getPackageName())
                .putExtra(EXTRA_KIND, kind);
        return PendingIntent.getBroadcast(
                context, kind, intent, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
    }

    private void updateNotification() {
        if (!active || session == null) return;
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        if (manager == null) return;
        if (manager.getNotificationChannel(CHANNEL_ID) == null) {
            NotificationChannel channel = new NotificationChannel(
                    CHANNEL_ID, "Now Playing", NotificationManager.IMPORTANCE_LOW);
            channel.setShowBadge(false);
            manager.createNotificationChannel(channel);
        }

        boolean isPlaying = rate != 0f;
        Notification.Builder builder = new Notification.Builder(context, CHANNEL_ID)
                .setSmallIcon(isPlaying ? android.R.drawable.ic_media_play : android.R.drawable.ic_media_pause)
                .setContentTitle(title.isEmpty() ? context.getApplicationInfo().loadLabel(context.getPackageManager()) : title)
                .setContentText(artist)
                .setOngoing(isPlaying)
                .setOnlyAlertOnce(true)
                .setCategory(Notification.CATEGORY_TRANSPORT)
                .setVisibility(Notification.VISIBILITY_PUBLIC);
        if (backgroundPlayback && Build.VERSION.SDK_INT >= 31) {
            builder.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
        }
        if (!album.isEmpty()) builder.setSubText(album);
        if (artwork != null) builder.setLargeIcon(artwork);

        Intent launch = context.getPackageManager().getLaunchIntentForPackage(context.getPackageName());
        if (launch != null) {
            PendingIntent contentIntent = PendingIntent.getActivity(
                    context, 0, launch, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
            builder.setContentIntent(contentIntent);
        }

        int actionCount = 0;
        int[] compact = new int[3];
        int compactCount = 0;
        if (handlesCommands && allows(Protocol.MEDIA_PREVIOUS)) {
            builder.addAction(new Notification.Action.Builder(
                    android.R.drawable.ic_media_previous, "Previous", commandIntent(Protocol.MEDIA_PREVIOUS)).build());
            compact[compactCount++] = actionCount++;
        }
        if (handlesCommands && (allows(Protocol.MEDIA_PLAY) || allows(Protocol.MEDIA_PAUSE) || allows(Protocol.MEDIA_TOGGLE_PLAY_PAUSE))) {
            int kind = isPlaying
                    ? (allows(Protocol.MEDIA_PAUSE) ? Protocol.MEDIA_PAUSE : Protocol.MEDIA_TOGGLE_PLAY_PAUSE)
                    : (allows(Protocol.MEDIA_PLAY) ? Protocol.MEDIA_PLAY : Protocol.MEDIA_TOGGLE_PLAY_PAUSE);
            int icon = isPlaying ? android.R.drawable.ic_media_pause : android.R.drawable.ic_media_play;
            String label = isPlaying ? "Pause" : "Play";
            builder.addAction(new Notification.Action.Builder(icon, label, commandIntent(kind)).build());
            compact[compactCount++] = actionCount++;
        }
        if (handlesCommands && allows(Protocol.MEDIA_NEXT)) {
            builder.addAction(new Notification.Action.Builder(
                    android.R.drawable.ic_media_next, "Next", commandIntent(Protocol.MEDIA_NEXT)).build());
            compact[compactCount++] = actionCount++;
        }

        Notification.MediaStyle style = new Notification.MediaStyle()
                .setMediaSession(session.getSessionToken());
        if (compactCount > 0) {
            int[] shown = new int[compactCount];
            System.arraycopy(compact, 0, shown, 0, compactCount);
            style.setShowActionsInCompactView(shown);
        }
        builder.setStyle(style);
        Notification notification = builder.build();
        if (backgroundPlayback && PlaybackService.update(owner, notification, isPlaying)) return;
        if (Build.VERSION.SDK_INT < 33
                || context.checkSelfPermission(Notifications.PERMISSION) == PackageManager.PERMISSION_GRANTED) {
            manager.notify(NOTIFICATION_ID, notification);
        }
    }

    private void cancelNotification() {
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        if (manager != null) {
            manager.cancel(NOTIFICATION_ID);
        }
    }

    private boolean allows(int kind) {
        return kind >= Protocol.MEDIA_PLAY && kind <= Protocol.MEDIA_SKIP_BACKWARD
                && (commandsMask & (1 << (kind - 1))) != 0;
    }

    private void dispatchCommand(int kind, long positionMs) {
        if (!active || !handlesCommands || !allows(kind)) return;
        ByteArrayOutputStream bytes = new ByteArrayOutputStream(13);
        DataOutputStream out = new DataOutputStream(bytes);
        try {
            out.writeInt(revision);
            out.writeByte(kind);
            out.writeLong(positionMs);
        } catch (IOException impossible) {
            throw new AssertionError(impossible);
        }
        writer.write(Protocol.NOW_PLAYING_COMMAND, bytes.toByteArray());
    }

    /** Maps Go's MediaCommandKind bitmask to Android's PlaybackState.ACTION_* flags. */
    static long actionsForMask(int mask) {
        long actions = 0L;
        if ((mask & (1 << (Protocol.MEDIA_PLAY - 1))) != 0) actions |= PlaybackState.ACTION_PLAY;
        if ((mask & (1 << (Protocol.MEDIA_PAUSE - 1))) != 0) actions |= PlaybackState.ACTION_PAUSE;
        if ((mask & (1 << (Protocol.MEDIA_TOGGLE_PLAY_PAUSE - 1))) != 0) actions |= PlaybackState.ACTION_PLAY_PAUSE;
        if ((mask & (1 << (Protocol.MEDIA_STOP - 1))) != 0) actions |= PlaybackState.ACTION_STOP;
        if ((mask & (1 << (Protocol.MEDIA_NEXT - 1))) != 0) actions |= PlaybackState.ACTION_SKIP_TO_NEXT;
        if ((mask & (1 << (Protocol.MEDIA_PREVIOUS - 1))) != 0) actions |= PlaybackState.ACTION_SKIP_TO_PREVIOUS;
        if ((mask & (1 << (Protocol.MEDIA_SEEK - 1))) != 0) actions |= PlaybackState.ACTION_SEEK_TO;
        if ((mask & (1 << (Protocol.MEDIA_SKIP_FORWARD - 1))) != 0) actions |= PlaybackState.ACTION_FAST_FORWARD;
        if ((mask & (1 << (Protocol.MEDIA_SKIP_BACKWARD - 1))) != 0) actions |= PlaybackState.ACTION_REWIND;
        return actions;
    }
}
