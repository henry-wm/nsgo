package android.graphics;

public class RenderEffect {
    public static RenderEffect createBlurEffect(float rx, float ry, Shader.TileMode mode) {
        return new RenderEffect();
    }

    public static RenderEffect createColorFilterEffect(ColorMatrixColorFilter filter) {
        return new RenderEffect();
    }

    public static RenderEffect createColorFilterEffect(ColorMatrixColorFilter filter, RenderEffect input) {
        return new RenderEffect();
    }
}
