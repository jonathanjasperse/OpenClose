package io.openclose.remote;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.pm.ActivityInfo;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.graphics.Color;
import android.net.Uri;
import android.os.Bundle;
import android.provider.OpenableColumns;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.webkit.*;
import org.json.JSONObject;
import org.json.JSONTokener;
import java.io.*;
import java.net.*;
import java.util.Map;
import java.util.concurrent.*;
import javax.net.ssl.HttpsURLConnection;
import javax.net.ssl.SSLException;

public final class MainActivity extends Activity {
    private static final String ORIGIN = "https://appassets.androidplatform.net";
    private final ExecutorService io = Executors.newFixedThreadPool(5);
    private volatile Remote remote;
    private volatile int generation;
    private volatile HttpsURLConnection events;
    private WebView web;
    private WebMessagePort port;
    private Voice voice;
    private final java.util.function.BiConsumer<String,Object> readerUpdates=this::post;
    private boolean resumed;
    private int pickerId;
    private String saveId;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        voice = new Voice(getAssets());
        ReaderService.notifyUI=readerUpdates;
        try { remote = Remote.restore(this); } catch (Exception ignored) { /* Pair again. */ }
        web = new WebView(this) {
            // Fields that ask for no suggestions, such as the one for typing
            // on the computer, may hold passwords the keyboard shouldn't learn.
            @Override public android.view.inputmethod.InputConnection onCreateInputConnection(android.view.inputmethod.EditorInfo info) {
                android.view.inputmethod.InputConnection typing = super.onCreateInputConnection(info);
                if ((info.inputType & android.text.InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS) != 0)
                    info.imeOptions |= android.view.inputmethod.EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING;
                return typing;
            }
        };
        web.setBackgroundColor(Color.BLACK);
        web.setOverScrollMode(WebView.OVER_SCROLL_NEVER);
        WebSettings settings = web.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setCacheMode(WebSettings.LOAD_NO_CACHE);
        settings.setBlockNetworkLoads(true);
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest req) { return true; }
            @Override public WebResourceResponse shouldInterceptRequest(WebView v, WebResourceRequest req) {
                String url = req.getUrl().toString();
                try {
                    if (url.startsWith(ORIGIN + "/")) {
                        String path = url.substring(ORIGIN.length()+1);
                        if (path.matches("image/[a-f0-9]{18}") && remote != null) {
                            HttpsURLConnection c = remote.connect("/file/" + path.substring(6));
                            InputStream body = Remote.checked(c);
                            String type = c.getContentType();
                            if (type != null && type.matches("image/(jpeg|png|gif|webp|bmp|avif)"))
                                return new WebResourceResponse(type, null, body);
                            body.close();
                        }
                        if (path.matches(Remote.SCREEN)) return screen(path);
                        if (path.matches("index[.]html|assets/[a-zA-Z0-9_.-]+")) {
                            String mime = path.endsWith(".js") ? "application/javascript" :
                                path.endsWith(".css") ? "text/css" : path.endsWith(".woff2") ? "font/woff2" : "text/html";
                            return new WebResourceResponse(mime, "utf-8", getAssets().open(path));
                        }
                    }
                } catch (IOException ignored) { }
                return new WebResourceResponse("text/plain","utf-8",null);
            }

            @Override public void onPageFinished(WebView v, String url) {
                if (!url.equals(ORIGIN + "/index.html") || port != null) return;
                WebMessagePort[] channel = web.createWebMessageChannel();
                port = channel[0];
                port.setWebMessageCallback(new WebMessagePort.WebMessageCallback() {
                    @Override public void onMessage(WebMessagePort port, WebMessage message) {
                        try { handle(new JSONObject(message.getData())); }
                        catch (Exception ignored) { post("failure", "Couldn't read this request."); }
                    }
                });
                web.postWebMessage(new WebMessage("ready", new WebMessagePort[]{channel[1]}), Uri.parse(ORIGIN));
                startStream();
            }
        });
        if (android.os.Build.VERSION.SDK_INT >= 30) {
            getWindow().setDecorFitsSystemWindows(false);
            web.setOnApplyWindowInsetsListener((v, insets) -> {
                android.graphics.Insets i = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.ime() | WindowInsets.Type.displayCutout());
                ((android.view.View)v.getParent()).setPadding(i.left, i.top, i.right, i.bottom);
                return WindowInsets.CONSUMED;
            });
        }
        getWindow().setBackgroundDrawable(new android.graphics.drawable.ColorDrawable(Color.BLACK));
        setContentView(web);
        web.loadUrl(ORIGIN + "/index.html");
    }

    /** A picture of the computer's screen for the page, or the reason there is
     *  none. Runs on the WebView's own thread for loading, not the main one. */
    private WebResourceResponse screen(String path) {
        Remote desktop = remote;
        String why;
        try {
            if (desktop == null) throw new Remote.Problem("Pair your computer in Settings first.");
            HttpsURLConnection c = desktop.screen(path);
            String number = c.getResponseCode() == 200 ? c.getHeaderField("X-Picture") : null;
            if (number != null && number.matches("[0-9]{1,20}") && "image/jpeg".equals(c.getContentType()))
                return new WebResourceResponse("image/jpeg",null,200,"OK",
                    Map.of("X-Picture",number,"X-Control","1".equals(c.getHeaderField("X-Control")) ? "1" : "0","Cache-Control","no-store"),c.getInputStream());
            why = Remote.problem(c);
        } catch (Exception e) { why = explain(e); }
        return new WebResourceResponse("text/plain","utf-8",503,"Unavailable",Map.of("Cache-Control","no-store"),
            new ByteArrayInputStream(why.getBytes(java.nio.charset.StandardCharsets.UTF_8)));
    }

    /** Lies the phone on its side, hides the system bars and keeps it awake. */
    private void fullScreen(boolean on) {
        setRequestedOrientation(on ? ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE : ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
        if (on) getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        else getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        if (android.os.Build.VERSION.SDK_INT >= 30) {
            android.view.WindowInsetsController bars = getWindow().getInsetsController();
            if (bars == null) return;
            bars.setSystemBarsBehavior(android.view.WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
            if (on) bars.hide(WindowInsets.Type.systemBars()); else bars.show(WindowInsets.Type.systemBars());
        } else if (on) getWindow().addFlags(WindowManager.LayoutParams.FLAG_FULLSCREEN);
        else getWindow().clearFlags(WindowManager.LayoutParams.FLAG_FULLSCREEN);
    }

    private void post(String type, Object data) { reply(0, type, data); }
    private void reply(int id, String type, Object value) {
        runOnUiThread(() -> {
            if (port == null || isDestroyed()) return;
            try {
                JSONObject msg = new JSONObject().put("id",id).put("type",type).put("data",value);
                port.postMessage(new WebMessage(msg.toString()));
            } catch (Exception ignored) { }
        });
    }

    private static String explain(Exception e) {
        if (e instanceof Remote.Problem) return e.getMessage();
        if (e instanceof SSLException) return "Couldn't verify this desktop. Check your clock and the pairing code.";
        return "Can't reach OpenClose. Check Tailscale on both devices and keep your PC awake.";
    }

    private void handle(JSONObject call) throws Exception {
        int id = call.getInt("id");
        String op = call.getString("op");
        JSONObject q = call.getJSONObject("data");
        Remote desktop = remote;
        switch (op) {
            case "address": reply(id,"ok",desktop == null ? "" : desktop.address()); return;
            case "fullscreen": fullScreen(q.optBoolean("on")); reply(id,"ok",true); return;
            case "retry": stopStream(); startStream(); reply(id,"ok",true); return;
            case "forget":
                ReaderService.stopReading();
                stopStream(); remote = null;
                getSharedPreferences("link",0).edit().clear().apply();
                reply(id,"ok",true); return;
            case "readerState":
                reply(id,"ok",ReaderService.state(this)); return;
            case "readerSettings":
                ReaderService.configure(this,q);
                reply(id,"ok",ReaderService.state(this)); return;
            case "warmReader":
                SpeechPlayer.warm(getAssets()); reply(id,"ok",true); return;
            case "speak":
                String text=q.optString("text","").trim();
                String key=q.optString("id","");
                if (!resumed || key.isEmpty() || text.isEmpty()) {
                    reply(id,"error","Open a reply with text to listen."); return;
                }
                try {
                    ReaderService.speak(this,key,text);
                    reply(id,"ok",true);
                } catch (RuntimeException ex) { reply(id,"error","Open the app and try playback again."); }
                return;
            case "toggleReader": ReaderService.toggle(); reply(id,"ok",true); return;
            case "stopReader": ReaderService.stopReading(); reply(id,"ok",true); return;
            case "start":
                ReaderService.stopReading();
                if (checkSelfPermission(Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
                    requestPermissions(new String[]{Manifest.permission.RECORD_AUDIO},3);
                    reply(id,"ok",""); return;
                }
                if (!resumed) { reply(id,"ok",""); return; }
                getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
                voice.start(this, (words,error) -> {
                    getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
                    reply(id,error.isEmpty() ? "ok":"error",error.isEmpty() ? words : error);
                }); return;
            case "release": case "cancel":
                voice.finish(op.equals("cancel")); reply(id,"ok",true); return;
            case "open":
                Uri target = Uri.parse(q.getString("url"));
                if ("https".equals(target.getScheme()) || "http".equals(target.getScheme())) {
                    try { startActivity(new Intent(Intent.ACTION_VIEW,target).addCategory(Intent.CATEGORY_BROWSABLE)); }
                    catch (RuntimeException e) { reply(id,"error","Install a browser to open this link."); return; }
                }
                reply(id,"ok",true); return;
            case "attach": case "save":
                boolean save = op.equals("save");
                Intent pick = new Intent(save ? Intent.ACTION_CREATE_DOCUMENT : Intent.ACTION_OPEN_DOCUMENT);
                pick.addCategory(Intent.CATEGORY_OPENABLE).setType(save ? "application/octet-stream" : "*/*");
                pickerId = id;
                if (save) {
                    saveId = q.getString("id");
                    pick.putExtra(Intent.EXTRA_TITLE,q.getString("name"));
                }
                try { startActivityForResult(pick,save ? 2 : 1); }
                catch (RuntimeException e) { reply(id,"error","Couldn't open the Android file picker."); }
                return;
        }
        io.execute(() -> {
            try {
                if (op.equals("pair")) {
                    Remote next = Remote.pair(this,q.getString("address"),q.getString("code"));
                    runOnUiThread(() -> {
                        if (isDestroyed()) return;
                        stopStream(); remote = next;
                        reply(id,"ok",next.address()); startStream();
                    });
                } else if (desktop == null) reply(id,"error","Pair your computer in Settings first.");
                else reply(id,"ok",new JSONTokener(desktop.request(op,q.toString())).nextValue());
            } catch (Exception e) { reply(id,"error",explain(e)); }
        });
    }

    @Override public void onRequestPermissionsResult(int code, String[] perms, int[] grants) {
        super.onRequestPermissionsResult(code,perms,grants);
        if (code == 3) post("failure", grants.length > 0 && grants[0] == PackageManager.PERMISSION_GRANTED ?
            "Microphone ready. Hold to talk." : "Allow microphone access in Android Settings to dictate.");
    }

    @Override protected void onActivityResult(int code, int result, Intent data) {
        super.onActivityResult(code,result,data);
        int id = pickerId;
        if (result != RESULT_OK || data == null || data.getData() == null) { reply(id,"ok",false); return; }
        Uri uri = data.getData();
        Remote desktop = remote;
        String file = saveId;
        io.execute(() -> {
            try {
                if (code == 1) {
                    String name = "Attachment.txt";
                    try (Cursor c = getContentResolver().query(uri,new String[]{OpenableColumns.DISPLAY_NAME},null,null,null)) {
                        if (c != null && c.moveToFirst()) name = c.getString(0);
                    }
                    try (InputStream in = getContentResolver().openInputStream(uri)) {
                        reply(id,"ok",new JSONObject(desktop.upload(name,in)));
                    }
                } else if (code == 2) {
                    try (InputStream in = desktop.file(file); OutputStream out = getContentResolver().openOutputStream(uri,"wt")) {
                        Remote.copy(in,out);
                    }
                    reply(id,"ok",true);
                }
            } catch (Exception e) { reply(id,"error",e instanceof Remote.Problem ? e.getMessage() :
                    "The file didn't transfer. Check the connection and try again."); }
        });
    }

    private void startStream() {
        if (!resumed || port == null || remote == null) return;
        int ticket = ++generation;
        Remote desktop = remote;
        io.execute(() -> {
            while (ticket == generation) {
                HttpsURLConnection c = null;
                try {
                    c = desktop.connect("/events");
                    if (ticket != generation) return;
                    events = c;
                    try (BufferedReader reader = new BufferedReader(new InputStreamReader(Remote.checked(c),"UTF-8"))) {
                        String line;
                        while ((line=reader.readLine()) != null && ticket == generation) {
                            JSONObject event = new JSONObject(line);
                            runOnUiThread(() -> { if (ticket == generation) post("event",event); });
                        }
                    }
                    throw new EOFException();
                } catch (Exception e) {
                    runOnUiThread(() -> { if (ticket == generation) post("offline",explain(e)); });
                    if (e instanceof Remote.Problem || e instanceof SSLException) return;
                } finally { if (c!=null) c.disconnect(); }
                try { Thread.sleep(3000); } catch (InterruptedException e) { return; }
            }
        });
    }

    private void stopStream() {
        ++generation;
        HttpsURLConnection old = events;
        events = null;
        if (old != null) io.execute(old::disconnect);
    }
    @Override protected void onResume() { super.onResume(); resumed=true; startStream(); }
    @Override protected void onPause() { resumed=false; voice.finish(true); stopStream(); super.onPause(); }
    @Override public void onBackPressed() { web.evaluateJavascript("window.goBack?.()", v -> {
        if (!"true".equals(v)) moveTaskToBack(true);
    }); }
    @Override protected void onDestroy() {
        if (ReaderService.notifyUI==readerUpdates) ReaderService.notifyUI=null;
        stopStream(); voice.close(); io.shutdownNow();
        if (port != null) port.close();
        web.destroy(); super.onDestroy();
    }
}
