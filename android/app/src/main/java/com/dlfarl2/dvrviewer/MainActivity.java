package com.dlfarl2.dvrviewer;

import android.app.Activity;
import android.app.PendingIntent;
import android.content.pm.ActivityInfo;
import android.content.BroadcastReceiver;
import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.hardware.usb.UsbDevice;
import android.hardware.usb.UsbManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Environment;
import android.provider.MediaStore;
import android.util.Log;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.widget.FrameLayout;
import android.webkit.URLUtil;
import android.webkit.WebChromeClient;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Toast;

import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;

/**
 * Hosts the DVR Viewer web interface (served by the Go code in the mobile package) in a
 * WebView, and connects it to a USB card reader.
 */
public class MainActivity extends Activity implements mobile.Host {
    private static final String TAG = "DvrViewer";
    private static final String ACTION_USB_PERMISSION = "com.dlfarl2.dvrviewer.USB_PERMISSION";

    private WebView web;
    private View fullscreenView; // the viewer's player while it is full screen
    private WebChromeClient.CustomViewCallback fullscreenCallback;
    private UsbManager usb;
    private UsbCardReader reader; // the open card reader, if any
    private volatile CountDownLatch permissionWait;
    private volatile boolean permissionGranted;

    private final BroadcastReceiver usbReceiver = new BroadcastReceiver() {
        @Override
        public void onReceive(Context context, Intent intent) {
            String action = intent.getAction();
            UsbDevice d = intent.getParcelableExtra(UsbManager.EXTRA_DEVICE);
            if (ACTION_USB_PERMISSION.equals(action)) {
                permissionGranted = intent.getBooleanExtra(UsbManager.EXTRA_PERMISSION_GRANTED, false);
                CountDownLatch w = permissionWait;
                if (w != null) w.countDown();
            } else if (UsbManager.ACTION_USB_DEVICE_DETACHED.equals(action)) {
                UsbCardReader r = reader;
                if (r != null && d != null && d.getDeviceName().equals(r.device.getDeviceName())) {
                    r.markDisconnected();
                    reader = null;
                    mobile.Mobile.cardRemoved("The card reader was unplugged. Plug it back in and press Search for SD card.");
                    runJs("window.dvrNativeEvent && dvrNativeEvent('removed')");
                    new Thread(r::close).start();
                }
            } else if (UsbManager.ACTION_USB_DEVICE_ATTACHED.equals(action)) {
                if (d != null && UsbCardReader.massStorageInterface(d) != null) {
                    runJs("window.dvrNativeEvent && dvrNativeEvent('attached')");
                }
            }
        }
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        usb = (UsbManager) getSystemService(Context.USB_SERVICE);

        IntentFilter f = new IntentFilter();
        f.addAction(ACTION_USB_PERMISSION);
        f.addAction(UsbManager.ACTION_USB_DEVICE_ATTACHED);
        f.addAction(UsbManager.ACTION_USB_DEVICE_DETACHED);
        if (Build.VERSION.SDK_INT >= 33) {
            registerReceiver(usbReceiver, f, Context.RECEIVER_NOT_EXPORTED);
        } else {
            registerReceiver(usbReceiver, f);
        }

        web = new WebView(this);
        setContentView(insetRoot(web));
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setMediaPlaybackRequiresUserGesture(false);
        // Identify the app in requests for map tiles (OpenStreetMap's tile usage policy).
        s.setUserAgentString(s.getUserAgentString() + " DVRViewer/" + mobile.Mobile.version());
        web.setWebViewClient(new WebViewClient() {
            // Keep the viewer inside the app; open other links (e.g. Google Maps) outside it.
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, android.webkit.WebResourceRequest request) {
                Uri u = request.getUrl();
                if ("127.0.0.1".equals(u.getHost())) return false;
                try {
                    startActivity(new Intent(Intent.ACTION_VIEW, u));
                } catch (Exception e) {
                    Toast.makeText(MainActivity.this, "No app to open " + u.getHost(), Toast.LENGTH_SHORT).show();
                }
                return true;
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            // The viewer asks for full screen (player element); show it over everything,
            // hide the system bars and turn to landscape.
            @Override
            public void onShowCustomView(View view, CustomViewCallback callback) {
                if (fullscreenView != null) {
                    callback.onCustomViewHidden();
                    return;
                }
                fullscreenView = view;
                fullscreenCallback = callback;
                ((FrameLayout) getWindow().getDecorView()).addView(view,
                        new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
                setSystemBarsHidden(true);
                setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE);
            }

            @Override
            public void onHideCustomView() {
                exitFullscreen();
            }
        });
        web.setDownloadListener((url, userAgent, contentDisposition, mimeType, length) ->
                saveToDownloads(url, URLUtil.guessFileName(url, contentDisposition, mimeType), mimeType));

        String url;
        try {
            url = mobile.Mobile.start(this, getCacheDir().getAbsolutePath());
        } catch (Exception e) {
            Toast.makeText(this, "Couldn't start: " + e.getMessage(), Toast.LENGTH_LONG).show();
            return;
        }
        // The start address carries the key the viewer's server asks for (it becomes a cookie).
        // The viewer calls /api/detect at start-up via its Search button flow.
        web.loadUrl(url);
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        // A card reader was plugged in while the app was open.
        if (UsbManager.ACTION_USB_DEVICE_ATTACHED.equals(intent.getAction())) {
            runJs("window.dvrNativeEvent && dvrNativeEvent('attached')");
        }
    }

    @Override
    protected void onDestroy() {
        try {
            unregisterReceiver(usbReceiver);
        } catch (Exception ignored) {
        }
        UsbCardReader r = reader;
        reader = null;
        mobile.Mobile.stop();
        if (r != null) r.close();
        if (web != null) web.destroy();
        super.onDestroy();
    }

    // The viewer's background, behind the status and navigation bars.
    private static final int BAR_COLOR = 0xFF111315;

    /**
     * Holds the viewer clear of the status bar, the navigation bar, any camera cutout and the
     * keyboard. Apps for Android 15 are drawn edge to edge, under the bars; older versions are
     * set up the same way here so every version behaves alike. The space behind the bars shows
     * the viewer's background.
     */
    @SuppressWarnings("deprecation")
    private View insetRoot(View content) {
        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(BAR_COLOR);
        root.addView(content, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        if (Build.VERSION.SDK_INT >= 30) {
            getWindow().setDecorFitsSystemWindows(false);
        } else {
            getWindow().getDecorView().setSystemUiVisibility(EDGE_TO_EDGE);
        }
        getWindow().setStatusBarColor(android.graphics.Color.TRANSPARENT);
        getWindow().setNavigationBarColor(android.graphics.Color.TRANSPARENT);
        root.setOnApplyWindowInsetsListener((v, insets) -> {
            if (Build.VERSION.SDK_INT >= 30) {
                android.graphics.Insets i = insets.getInsets(WindowInsets.Type.systemBars()
                        | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
                v.setPadding(i.left, i.top, i.right, i.bottom);
                return WindowInsets.CONSUMED; // the viewer has the room already
            }
            v.setPadding(insets.getSystemWindowInsetLeft(), insets.getSystemWindowInsetTop(),
                    insets.getSystemWindowInsetRight(), insets.getSystemWindowInsetBottom());
            return insets.consumeSystemWindowInsets();
        });
        return root;
    }

    // Android 10 (before setDecorFitsSystemWindows): lay the window out under the bars.
    @SuppressWarnings("deprecation")
    private static final int EDGE_TO_EDGE = View.SYSTEM_UI_FLAG_LAYOUT_STABLE
            | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION;

    private void exitFullscreen() {
        if (fullscreenView == null) return;
        ((FrameLayout) getWindow().getDecorView()).removeView(fullscreenView);
        fullscreenView = null;
        setSystemBarsHidden(false);
        setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
        if (fullscreenCallback != null) {
            fullscreenCallback.onCustomViewHidden();
            fullscreenCallback = null;
        }
    }

    @SuppressWarnings("deprecation")
    private void setSystemBarsHidden(boolean hidden) {
        View decor = getWindow().getDecorView();
        if (Build.VERSION.SDK_INT >= 30) {
            WindowInsetsController c = decor.getWindowInsetsController();
            if (c == null) return;
            if (hidden) {
                c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
                c.hide(WindowInsets.Type.systemBars());
            } else {
                c.show(WindowInsets.Type.systemBars());
            }
        } else {
            decor.setSystemUiVisibility(hidden
                    ? EDGE_TO_EDGE | View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                    | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                    : EDGE_TO_EDGE);
        }
    }

    @Override
    public void onBackPressed() {
        // Close an open dialog in the viewer first; otherwise leave the app.
        web.evaluateJavascript("window.dvrBack ? dvrBack() : false", v -> {
            if (!"true".equals(v)) MainActivity.super.onBackPressed();
        });
    }

    private void runJs(String js) {
        runOnUiThread(() -> {
            if (web != null) web.evaluateJavascript(js, null);
        });
    }

    /**
     * Called by the Go server (on a background thread) when the viewer's Search button is
     * pressed: find a card reader, ask for permission if needed, and open the DVR card.
     */
    @Override
    public mobile.Device findCard() throws Exception {
        UsbCardReader old = reader;
        if (old != null) {
            reader = null;
            old.close();
        }
        boolean sawReader = false;
        String lastError = null;
        for (UsbDevice d : usb.getDeviceList().values()) {
            if (UsbCardReader.massStorageInterface(d) == null) continue;
            sawReader = true;
            if (!usb.hasPermission(d) && !requestPermission(d)) {
                lastError = "Permission to use the card reader was not given. Press Search again and choose Allow.";
                continue;
            }
            try {
                UsbCardReader r = UsbCardReader.open(usb, d);
                reader = r;
                return r;
            } catch (IOException e) {
                Log.w(TAG, "open " + d.getDeviceName() + ": " + e.getMessage());
                lastError = e.getMessage();
            }
        }
        if (!sawReader) {
            throw new Exception("No USB card reader found. Plug in the reader (with the DVR's SD card in it) and press Search again.");
        }
        throw new Exception(lastError != null ? lastError : "No DVR card found in the card reader.");
    }

    private boolean requestPermission(UsbDevice d) throws InterruptedException {
        permissionGranted = false;
        permissionWait = new CountDownLatch(1);
        Intent i = new Intent(ACTION_USB_PERMISSION).setPackage(getPackageName());
        int flags = Build.VERSION.SDK_INT >= 31 ? PendingIntent.FLAG_MUTABLE : 0;
        PendingIntent pi = PendingIntent.getBroadcast(this, 0, i, flags);
        runOnUiThread(() -> usb.requestPermission(d, pi));
        permissionWait.await(120, TimeUnit.SECONDS);
        permissionWait = null;
        return permissionGranted || usb.hasPermission(d);
    }

    /** Copies an exported clip from the local server into the phone's Downloads folder. */
    private void saveToDownloads(String url, String name, String mimeType) {
        Toast.makeText(this, "Saving " + name + "…", Toast.LENGTH_SHORT).show();
        new Thread(() -> {
            String msg;
            Uri item = null;
            ContentResolver cr = getContentResolver();
            try {
                ContentValues v = new ContentValues();
                v.put(MediaStore.Downloads.DISPLAY_NAME, name);
                v.put(MediaStore.Downloads.MIME_TYPE, mimeType != null ? mimeType : "video/quicktime");
                v.put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/DVR Viewer");
                v.put(MediaStore.Downloads.IS_PENDING, 1);
                item = cr.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
                if (item == null) throw new IOException("couldn't create the file");
                HttpURLConnection c = (HttpURLConnection) new URL(url).openConnection();
                // The viewer's server only answers with the page's key (cookie).
                String cookie = android.webkit.CookieManager.getInstance().getCookie(url);
                if (cookie != null) c.setRequestProperty("Cookie", cookie);
                try (InputStream is = c.getInputStream(); OutputStream os = cr.openOutputStream(item)) {
                    byte[] buf = new byte[256 * 1024];
                    int n;
                    while ((n = is.read(buf)) > 0) os.write(buf, 0, n);
                } finally {
                    c.disconnect();
                }
                v.clear();
                v.put(MediaStore.Downloads.IS_PENDING, 0);
                cr.update(item, v, null, null);
                msg = "Saved to Downloads/DVR Viewer: " + name;
            } catch (Exception e) {
                if (item != null) cr.delete(item, null, null);
                msg = "Couldn't save " + name + ": " + e.getMessage();
            }
            String m = msg;
            runOnUiThread(() -> Toast.makeText(this, m, Toast.LENGTH_LONG).show());
        }).start();
    }
}
