package dev.oneo.nsgo;

import android.content.Context;

final class NsgoView {
    private final Context context = new Context();
    boolean visible, kept;
    Context getContext() { return context; }
    boolean canStartPlaybackService() { return visible; }
    void setPlaybackServiceActive(boolean active) { kept = active; }
}
