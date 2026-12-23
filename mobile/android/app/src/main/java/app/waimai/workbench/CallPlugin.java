package app.waimai.workbench;

import android.content.Intent;

import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;

/** What the page calls when a voice call starts and ends (see CallService). */
@CapacitorPlugin(name = "Call")
public class CallPlugin extends Plugin {
    /**
     * The call starts with the app on screen, so the service is started as an
     * ordinary one and makes itself a foreground one. Started with
     * startForegroundService instead, Android kills the app when the service
     * stops before it got to startForeground: when Android refuses the
     * microphone kind, or when the call ends at once and stop() comes first
     * (review 5b80f72 X1-1, X1-2). From the background Android refuses the
     * start (8 to 11 too, which let startForegroundService through): the
     * call is rejected, and the page asks again when the app is in front
     * (web/src/riderCall.ts hold, holdAgain; review 21f1e0c X1-4).
     */
    @PluginMethod
    public void start(PluginCall call) {
        try {
            Intent service = new Intent(getContext(), CallService.class).putExtra("title", call.getString("title"));
            getContext().startService(service);
            call.resolve();
        } catch (RuntimeException e) {
            call.reject(String.valueOf(e.getMessage()));
        }
    }

    @PluginMethod
    public void stop(PluginCall call) {
        try {
            getContext().stopService(new Intent(getContext(), CallService.class));
        } catch (RuntimeException e) {
            // nothing running
        }
        call.resolve();
    }
}
