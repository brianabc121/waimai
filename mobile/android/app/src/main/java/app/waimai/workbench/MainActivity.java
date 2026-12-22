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

    /**
     * What a page may ask of the shell: only to open the workbench again, and
     * only the shell's own page for when the server cannot be reached. Every
     * page and frame the WebView loads is given this object, so anything
     * embedded in the workbench (a map, a link's preview) could call it over
     * and over and keep the app reloading (review 21f1e0c X1-5).
     */
    static final class Shell {
        private final Bridge bridge;

        Shell(Bridge bridge) {
            this.bridge = bridge;
        }

        @JavascriptInterface
        public void retry() {
            // called on the WebView's own thread; its address is read on the UI thread
            bridge.getActivity().runOnUiThread(() -> {
                String at = bridge.getWebView().getUrl();
                String offline = bridge.getErrorUrl();
                if (at != null && offline != null && at.startsWith(offline)) {
                    bridge.reload();
                }
            });
        }
    }
}
