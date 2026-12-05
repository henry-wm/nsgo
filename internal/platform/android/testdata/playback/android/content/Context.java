package android.content;

import android.app.NotificationManager;
import android.app.Service;
import android.content.pm.PackageManager;
import android.os.PowerManager;

public class Context {
    public static final NotificationManager notifications = new NotificationManager();
    public static final PowerManager power = new PowerManager();
    public static Intent pending;
    public static boolean refuseStart;
    public Context getApplicationContext() { return this; }
    public PackageManager getPackageManager() { return new PackageManager(); }
    public <T> T getSystemService(Class<T> type) {
        return type.cast(type == PowerManager.class ? power : notifications);
    }
    public String getPackageName() { return "dev.nsgo.playback.test"; }
    public ComponentName startForegroundService(Intent intent) {
        if (refuseStart) throw new IllegalStateException("start refused");
        pending = intent;
        return new ComponentName(this, Service.class);
    }
    public boolean stopService(Intent intent) {
        pending = null;
        if (Service.running != null) Service.running.stopSelf();
        return true;
    }
}
