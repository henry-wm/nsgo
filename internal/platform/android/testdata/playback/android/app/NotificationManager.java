package android.app;
public final class NotificationManager {
    public Notification latest;
    public void notify(int id, Notification notification) { latest = notification; }
}
