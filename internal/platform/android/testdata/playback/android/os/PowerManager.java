package android.os;

public final class PowerManager {
    public static final int PARTIAL_WAKE_LOCK = 1;
    public int held;
    public WakeLock newWakeLock(int type, String tag) { return new WakeLock(); }
    public final class WakeLock {
        private boolean active;
        public boolean isHeld() { return active; }
        public void acquire() { active = true; held++; }
        public void release() { active = false; held--; }
    }
}
