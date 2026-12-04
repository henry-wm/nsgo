package android.graphics;

import java.util.ArrayList;
import java.util.List;

public class RenderNode {
    private static int nextId;
    public final int id = ++nextId;
    public final String name;
    public final List<RenderNode> children = new ArrayList<>();
    public boolean discarded;
    private RecordingCanvas recording;

    public RenderNode(String name) {
        this.name = name + "#" + id;
    }

    public boolean setPosition(int left, int top, int right, int bottom) { return true; }

    public boolean setClipToBounds(boolean clipToBounds) { return true; }

    public boolean setAlpha(float alpha) { return true; }

    public boolean setRenderEffect(RenderEffect effect) { return true; }

    public RecordingCanvas beginRecording() {
        discarded = false;
        recording = new RecordingCanvas();
        return recording;
    }

    public void endRecording() {
        children.clear();
        if (recording != null) {
            children.addAll(recording.drawnNodes);
            recording = null;
        }
    }

    public void discardDisplayList() {
        children.clear();
        discarded = true;
    }
}
