package android.app;

import android.content.Context;
import android.content.Intent;
import android.os.IBinder;

public class Service extends Context {
    public static final int START_NOT_STICKY = 2, STOP_FOREGROUND_REMOVE = 1;
    public static Service running;
    public static boolean refusePromotion;
    public int foregroundType;
    public int onStartCommand(Intent intent, int flags, int startId) { return START_NOT_STICKY; }
    public void onDestroy() {}
    public IBinder onBind(Intent intent) { return null; }
    public void startForeground(int id, Notification n) { startForeground(id, n, 0); }
    public void startForeground(int id, Notification n, int type) {
        if (refusePromotion) throw new IllegalStateException("foreground refused");
        foregroundType = type;
        notifications.notify(id, n);
    }
    public void stopForeground(int remove) { notifications.latest = null; }
    public void stopSelf() { stopSelf(1); }
    public void stopSelf(int startId) {
        if (running == this) running = null;
        onDestroy();
    }
}
