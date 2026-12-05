package android.content.pm;
import android.content.ComponentName;

public final class PackageManager {
    public static boolean declared;
    public static class NameNotFoundException extends Exception {}
    public ServiceInfo getServiceInfo(ComponentName name, int flags) throws NameNotFoundException {
        if (!declared) throw new NameNotFoundException();
        return new ServiceInfo();
    }
}
