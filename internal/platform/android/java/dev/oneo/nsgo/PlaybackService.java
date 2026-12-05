package dev.oneo.nsgo;

import android.app.Notification;
import android.app.NotificationManager;
import android.app.Service;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.PowerManager;
import android.util.Log;

/** Keeps the standalone app's view and engine alive while its Now Playing session plays. Runs on the UI thread. */
public final class PlaybackService extends Service {
    private static final String TAG = "nsgo";
    private static final long PAUSE_GRACE_MS = 5 * 60 * 1000;
    private static final Handler ui = new Handler(Looper.getMainLooper());
    private static Session current;
    private static PlaybackService instance;

    private PowerManager.WakeLock wake;

    private static final class Session {
        final NsgoView owner;
        final Context context;
        final Runnable idle;
        Notification notification;
        boolean playing = true;

        Session(NsgoView owner, Notification notification) {
            this.owner = owner;
            this.context = owner.getContext().getApplicationContext();
            this.notification = notification;
            this.idle = () -> {
                if (current == this && !playing) stop(owner);
            };
        }
    }

    static boolean declared(Context context) {
        try {
            context.getPackageManager().getServiceInfo(new ComponentName(context, PlaybackService.class), 0);
            return true;
        } catch (PackageManager.NameNotFoundException ignored) {
            return false;
        }
    }

    /** Returns true when the service owns the notification for this publication. */
    static boolean update(NsgoView owner, Notification notification, boolean playing) {
        Session session = current;
        if (session == null) {
            if (!playing || !owner.canStartPlaybackService()) return false;
            session = new Session(owner, notification);
            current = session;
            owner.setPlaybackServiceActive(true);
            try {
                session.context.startForegroundService(new Intent(session.context, PlaybackService.class));
            } catch (RuntimeException e) {
                Log.w(TAG, "could not start media playback service", e);
                stop(owner);
                return false;
            }
            return true;
        }
        if (session.owner != owner) return false;
        session.notification = notification;
        if (session.playing != playing) {
            session.playing = playing;
            if (playing) ui.removeCallbacks(session.idle);
            else ui.postDelayed(session.idle, PAUSE_GRACE_MS);
        }
        if (instance != null) {
            instance.updateWakeLock(playing);
            NotificationManager manager = instance.getSystemService(NotificationManager.class);
            if (manager != null) manager.notify(NowPlaying.NOTIFICATION_ID, notification);
        }
        return true;
    }

    static void stop(NsgoView owner) {
        Session session = current;
        if (session == null || session.owner != owner) return;
        current = null;
        ui.removeCallbacks(session.idle);
        owner.setPlaybackServiceActive(false);
        PlaybackService service = instance;
        instance = null;
        if (service != null) {
            service.updateWakeLock(false);
            service.stopForeground(STOP_FOREGROUND_REMOVE);
            service.stopSelf();
        } else {
            session.context.stopService(new Intent(session.context, PlaybackService.class));
        }
    }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        Session session = current;
        if (session == null) {
            stopSelf(startId);
            return START_NOT_STICKY;
        }
        instance = this;
        try {
            if (Build.VERSION.SDK_INT >= 29) {
                startForeground(NowPlaying.NOTIFICATION_ID, session.notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK);
            } else {
                startForeground(NowPlaying.NOTIFICATION_ID, session.notification);
            }
            updateWakeLock(session.playing);
        } catch (RuntimeException e) {
            Log.w(TAG, "media playback service could not enter the foreground", e);
            stop(session.owner);
        }
        return START_NOT_STICKY;
    }

    private void updateWakeLock(boolean playing) {
        if (playing && wake == null) {
            PowerManager power = getSystemService(PowerManager.class);
            if (power != null) {
                wake = power.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, getPackageName() + ":playback");
                wake.acquire();
            }
        } else if (!playing && wake != null) {
            if (wake.isHeld()) wake.release();
            wake = null;
        }
    }

    @Override public void onDestroy() {
        if (instance == this && current != null) {
            Session session = current;
            current = null;
            instance = null;
            ui.removeCallbacks(session.idle);
            session.owner.setPlaybackServiceActive(false);
        }
        updateWakeLock(false);
        super.onDestroy();
    }

    @Override public IBinder onBind(Intent intent) { return null; }
}
