package android.os;

import java.util.ArrayList;

public final class Handler {
    public static final ArrayList<Runnable> delayed = new ArrayList<>();
    public Handler(Looper looper) {}
    public void postDelayed(Runnable task, long delay) { delayed.add(task); }
    public void removeCallbacks(Runnable task) { delayed.remove(task); }
    public static void expire() { delayed.remove(0).run(); }
}
