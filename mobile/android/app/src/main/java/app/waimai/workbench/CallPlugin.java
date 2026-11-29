package app.waimai.workbench;

import android.content.Intent;

import androidx.core.content.ContextCompat;

import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;

/** What the page calls when a voice call starts and ends (see CallService). */
@CapacitorPlugin(name = "Call")
public class CallPlugin extends Plugin {
    @PluginMethod
    public void start(PluginCall call) {
        try {
            Intent service = new Intent(getContext(), CallService.class).putExtra("title", call.getString("title"));
            ContextCompat.startForegroundService(getContext(), service);
            call.resolve();
        } catch (RuntimeException e) {
            call.reject(String.valueOf(e.getMessage()));
        }
    }

    @PluginMethod
    public void stop(PluginCall call) {
        getContext().stopService(new Intent(getContext(), CallService.class));
        call.resolve();
    }
}
