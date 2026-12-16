package app.waimai.workbench;

import android.os.Bundle;
import android.webkit.JavascriptInterface;

import com.getcapacitor.Bridge;
import com.getcapacitor.BridgeActivity;

public class MainActivity extends BridgeActivity {
    @Override
    public void onCreate(Bundle savedInstanceState) {
        registerPlugin(CallPlugin.class);
        super.onCreate(savedInstanceState);
        // The page shown when the server cannot be reached (www/offline.html)
        // is a local one without Capacitor: its Retry asks for the
        // workbench's own address again through this, not for itself
        // (review 5b80f72 X1-8).
        if (bridge != null && bridge.getWebView() != null) {
            bridge.getWebView().addJavascriptInterface(new Shell(bridge), "WorkbenchShell");
        }
    }

    /** What any page may ask of the shell: only to open the workbench again. */
    static final class Shell {
        private final Bridge bridge;

        Shell(Bridge bridge) {
            this.bridge = bridge;
        }

        @JavascriptInterface
        public void retry() {
            bridge.reload();
        }
    }
}
