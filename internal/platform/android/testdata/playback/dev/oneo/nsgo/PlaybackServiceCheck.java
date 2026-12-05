package dev.oneo.nsgo;

import android.app.Notification;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.os.Handler;

public final class PlaybackServiceCheck {
    private static void require(boolean value, String message) {
        if (!value) throw new AssertionError(message);
    }

    private static PlaybackService startPending() {
        Intent start = Context.pending;
        require(start != null, "no service start is pending");
        Context.pending = null;
        PlaybackService service = new PlaybackService();
        Service.running = service;
        require(service.onStartCommand(start, 0, 1) == Service.START_NOT_STICKY, "service would restart a dead app");
        return service;
    }

    public static void main(String[] args) {
        NsgoView player = new NsgoView();
        require(!PlaybackService.declared(player.getContext()), "undeclared service is available");
        PackageManager.declared = true;
        require(PlaybackService.declared(player.getContext()), "declared service is unavailable");

        Notification first = new Notification();
        require(!PlaybackService.update(player, first, true), "hidden view started a service");
        player.visible = true;
        require(!PlaybackService.update(player, first, false), "paused publication started a service");
        require(PlaybackService.update(player, first, true) && player.kept, "visible play did not retain the owner");
        PlaybackService.stop(new NsgoView());
        require(player.kept && Context.pending != null, "another view stopped the owner");

        player.visible = false;
        Notification next = new Notification();
        require(PlaybackService.update(player, next, true), "the owner cannot update its pending notification while hidden");
        PlaybackService service = startPending();
        require(service.foregroundType == ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK, "wrong service type");
        require(Context.notifications.latest == next && Context.power.held == 1, "service lost the latest playback or wake state");

        PlaybackService.update(player, next, false);
        PlaybackService.update(player, new Notification(), false);
        require(player.kept && Context.power.held == 0 && Handler.delayed.size() == 1, "pause did not retain the owner without wake");
        PlaybackService.update(player, next, true);
        require(Context.power.held == 1 && Handler.delayed.isEmpty(), "resume did not cancel idle teardown");
        PlaybackService.update(player, next, false);
        Handler.expire();
        require(Service.running == null && !player.kept && Context.power.held == 0, "grace expiry leaked the session");
        require(Context.notifications.latest == null, "grace expiry leaked the notification");

        player.visible = true;
        Context.refuseStart = true;
        require(!PlaybackService.update(player, first, true) && !player.kept, "refused start leaked the owner");
        Context.refuseStart = false;
        require(PlaybackService.update(player, first, true), "could not retry");
        PlaybackService.stop(player);
        require(Context.pending == null && !player.kept, "clear before promotion leaked the pending service");
        require(PlaybackService.update(player, first, true), "could not start after clear");
        Service.refusePromotion = true;
        startPending();
        require(Service.running == null && !player.kept && Context.power.held == 0, "failed promotion leaked the owner");
        Service.refusePromotion = false;
        require(PlaybackService.update(player, first, true), "could not start after refused promotion");
        service = startPending();
        service.stopSelf();
        require(!player.kept && Context.power.held == 0, "system stop leaked the session");
    }
}
