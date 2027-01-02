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
import java.security.cert.CertificateException;

public final class MainActivity extends Activity {
    private static final String ORIGIN = "https://appassets.androidplatform.net";
    private final ExecutorService io = Executors.newFixedThreadPool(5);
    private volatile Remote remote;
    private volatile int generation;
    private volatile HttpsURLConnection events;
    private WebView web;
    private WebMessagePort port;
    private Voice voice;
    private ProjectPage page; // of a project, in front of the app
    private final java.util.function.BiConsumer<String,Object> readerUpdates=this::post;
    private boolean resumed;
    private int top; // how much of the page is behind the status bar, in the page's pixels
    private int pickerId;
    private String saveId;
    private String driveFolder, photoId;
    private final java.util.List<Uri> shared = new java.util.ArrayList<>(); // from another app, until a folder is chosen
    private String sharedText;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        voice = new Voice(getAssets());
        ReaderService.notifyUI=readerUpdates;
        for (int tries = 0; tries < 4; ++tries) {
            try { remote = Remote.restore(this); break; }
            catch (Exception e) { // the key store may be busy, just after an update for one
                android.util.Log.w("OpenClose","The pairing couldn't be read: " + e.getClass().getSimpleName());
                android.os.SystemClock.sleep(150);
            }
        }
        Drive.remote = remote;
        Drive.notifyUI = readerUpdates;
        io.execute(() -> Drive.tidy(getApplicationContext()));
        take(getIntent());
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
        if (android.os.Build.VERSION.SDK_INT >= 33) listenForBack();
        web.setOverScrollMode(WebView.OVER_SCROLL_NEVER);
        WebSettings settings = web.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true); // how Drive's lists are sorted, and the size of chats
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
                            WebResourceResponse r = picture(remote.connect("/file/" + path.substring(6)));
                            if (r != null) return r;
                        }
                        // The icon of a website that a reply in a chat names.
                        if (path.matches("icon/[a-f0-9]{18}/[a-z0-9.-]{3,253}") && remote != null) {
                            WebResourceResponse r = picture(remote.connect("/" + path));
                            if (r != null) return r;
                        }
                        if (path.matches(Remote.SCREEN)) return screen(path);
                        if (path.startsWith("drive/")) return Drive.serve(getApplicationContext(),req);
                        if (path.matches("index[.]html|assets/[a-zA-Z0-9_.-]+")) {
                            String mime = path.endsWith(".js") ? "application/javascript" :
                                path.endsWith(".css") ? "text/css" : path.endsWith(".woff2") ? "font/woff2" : "text/html";
                            // So the first thing drawn is in the right look.
                            if (path.equals("index.html") && lightLook()) return new WebResourceResponse(mime,"utf-8",lightPage());
                            return new WebResourceResponse(mime, "utf-8", getAssets().open(path));
                        }
                    }
                } catch (IOException ignored) { }
                return new WebResourceResponse("text/plain","utf-8",null);
            }

            // Every page in the app shares one process. When a heavy page of a
            // project uses it up, the app starts over instead of closing.
            @Override public boolean onRenderProcessGone(WebView v, RenderProcessGoneDetail d) {
                new android.os.Handler(getMainLooper()).post(MainActivity.this::recreate);
                return true;
            }

            @Override public void onPageCommitVisible(WebView v, String url) { tellTop(); }

            @Override public void onPageFinished(WebView v, String url) {
                tellTop();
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
                tellShared();
            }
        });
        if (android.os.Build.VERSION.SDK_INT >= 30) {
            getWindow().setDecorFitsSystemWindows(false);
            web.setOnApplyWindowInsetsListener((v, insets) -> {
                android.graphics.Insets i = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.ime() | WindowInsets.Type.displayCutout());
                // Chats run up behind the status bar. The page keeps the rest clear of it.
                ((android.view.View)v.getParent()).setPadding(i.left, 0, i.right, i.bottom);
                top = Math.round(i.top / getResources().getDisplayMetrics().density);
                tellTop();
                return WindowInsets.CONSUMED;
            });
        }
        setContentView(web);
        dress();
        web.loadUrl(ORIGIN + "/index.html");
    }

    private static WebResourceResponse picture(HttpsURLConnection c) throws IOException {
        InputStream body = Remote.checked(c);
        String type = c.getContentType();
        if (type != null && type.matches("image/(jpeg|png|gif|webp|bmp|avif|x-icon)"))
            return new WebResourceResponse(type, null, body);
        body.close();
        return null;
    }

    private void tellTop() {
        web.evaluateJavascript("document.documentElement.style.setProperty('--top','" + top + "px')",null);
    }

    private boolean lightLook() { return getSharedPreferences("look",0).getBoolean("light",false); }

    private InputStream lightPage() throws IOException {
        try (InputStream in = getAssets().open("index.html")) {
            String page = new String(Remote.read(in,1<<20),java.nio.charset.StandardCharsets.UTF_8);
            return new ByteArrayInputStream(page.replaceFirst("<html lang=\"en\"","<html lang=\"en\" data-theme=\"light\"")
                .getBytes(java.nio.charset.StandardCharsets.UTF_8));
        }
    }

    /** Has everything around the page match its look: the colour behind it, and
     *  behind Android's bars, whose icons turn dark on a light one. */
    private void dress() {
        boolean light = lightLook();
        int ground = light ? Color.WHITE : Color.BLACK;
        web.setBackgroundColor(ground);
        getWindow().setBackgroundDrawable(new android.graphics.drawable.ColorDrawable(ground));
        if (android.os.Build.VERSION.SDK_INT >= 30) {
            int dark = android.view.WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
            android.view.WindowInsetsController bars = web.getWindowInsetsController();
            if (bars != null) bars.setSystemBarsAppearance(light ? dark : 0,dark);
            clock(light);
        } else {
            int dark = android.view.View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR | android.view.View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
            int now = web.getSystemUiVisibility();
            web.setSystemUiVisibility(light ? now | dark : now & ~dark);
        }
        getWindow().setStatusBarColor(android.os.Build.VERSION.SDK_INT >= 30 ? Color.TRANSPARENT : ground);
        getWindow().setNavigationBarColor(ground);
        // The screen Android shows while the app starts next time.
        if (android.os.Build.VERSION.SDK_INT >= 31) getSplashScreen().setSplashScreenTheme(
            light ? android.R.style.Theme_Material_Light_NoActionBar : android.R.style.Theme_Material_NoActionBar);
    }

    /** Dark signs in the status bar for a light page behind it, or light ones. */
    private void clock(boolean light) {
        if (android.os.Build.VERSION.SDK_INT < 30) return;
        int dark = android.view.WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS;
        android.view.WindowInsetsController bars = web.getWindowInsetsController();
        if (bars != null) bars.setSystemBarsAppearance(light ? dark : 0,dark);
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

    private int pagesClosed; // so that one closed while it was opening stays closed
    private void closePage() {
        pagesClosed++;
        if (page != null) page.close();
        page = null;
    }

    /** Hides the system bars and keeps the phone awake, on its side if turn is set. */
    private void fullScreen(boolean on, boolean turn) {
        setRequestedOrientation(on && turn ? ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE : ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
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

    /** Whether another computer answered. A connection that drops while it is
     *  being secured is an SSLException too, and is worth another try. */
    private static boolean wrongDesktop(Throwable e) {
        for (; e != null; e = e.getCause()) if (e instanceof CertificateException) return true;
        return false;
    }

    private String explain(Exception e) {
        if (e instanceof Remote.Problem) return e.getMessage();
        if (wrongDesktop(e)) return "Couldn't verify this desktop. Check your clock and the pairing code.";
        if (keptOffTheNetwork()) return "Can't reach OpenClose. In Android Settings, open Apps, OpenClose, Permissions and allow Nearby devices. Then check Tailscale on both devices.";
        return "Can't reach OpenClose. Check Tailscale on both devices and keep your PC awake.";
    }

    /** From Android 17 on, an app may only reach devices nearby if the user
     *  allows it. Android's documentation doesn't say whether that covers a
     *  computer on Tailscale, so the app asks, and tries whatever the answer. */
    private static final String NEARBY = "android.permission.ACCESS_LOCAL_NETWORK";
    private JSONObject pairing; // goes on once that is answered

    private boolean keptOffTheNetwork() {
        return android.os.Build.VERSION.SDK_INT >= 37 && getApplicationInfo().targetSdkVersion >= 37
            && checkSelfPermission(NEARBY) != PackageManager.PERMISSION_GRANTED;
    }

    /** For a phone that was paired before it had Android 17. Asked once. */
    private void askForTheNetwork() {
        if (remote == null || !keptOffTheNetwork() || getPreferences(0).getBoolean("askedForNetwork",false)) return;
        getPreferences(0).edit().putBoolean("askedForNetwork",true).apply();
        requestPermissions(new String[]{NEARBY},7);
    }

    private void handle(JSONObject call) throws Exception {
        int id = call.getInt("id");
        String op = call.getString("op");
        JSONObject q = call.getJSONObject("data");
        Remote desktop = remote;
        switch (op) {
            case "pair":
                if (pairing == null && keptOffTheNetwork()) {
                    pairing = call;
                    requestPermissions(new String[]{NEARBY},7);
                    return;
                }
                pairing = null;
                break;
            case "address": reply(id,"ok",desktop == null ? "" : desktop.address()); return;
            case "look":
                getSharedPreferences("look",0).edit().putBoolean("light",q.getBoolean("light")).apply();
                dress(); reply(id,"ok",true); return;
            case "bars": clock(q.getBoolean("light")); reply(id,"ok",true); return;
            case "fullscreen": fullScreen(q.optBoolean("on"),q.optBoolean("turn",true)); reply(id,"ok",true); return;
            case "pagePlace":
                if (page != null) page.place(q.getDouble("x"),q.getDouble("y"),q.getDouble("width"),q.getDouble("height"));
                reply(id,"ok",true); return;
            case "pageReload": if (page != null) page.reload(); reply(id,"ok",true); return;
            case "pageBack": reply(id,"ok",page != null && page.back()); return;
            case "pageClose": closePage(); reply(id,"ok",true); return;
            case "pageOpen":
                closePage();
                if (desktop == null) { reply(id,"error","Pair your computer in Settings first."); return; }
                int before = pagesClosed;
                io.execute(() -> {
                    try {
                        ProjectPage next = new ProjectPage(this,desktop,q.getString("id"),q.getInt("port"),readerUpdates);
                        runOnUiThread(() -> {
                            if (isDestroyed() || before != pagesClosed) { next.close(); return; }
                            closePage();
                            page = next;
                            page.show(q.optString("path","/"));
                            reply(id,"ok",true);
                        });
                    } catch (Exception e) { reply(id,"error",explain(e)); }
                });
                return;
            case "retry": stopStream(); startStream(); reply(id,"ok",true); return;
            case "forget":
                ReaderService.stopReading();
                closePage();
                stopStream(); remote = null; Drive.remote = null;
                io.execute(() -> Drive.forget(getApplicationContext()));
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
            case "updateAllow":
                // Android lets each app install others only if the user says so there.
                try { startActivity(new Intent(android.provider.Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,Uri.parse("package:"+getPackageName()))); }
                catch (RuntimeException e) { reply(id,"error","In Android Settings, open Apps, OpenClose and allow it to install unknown apps."); return; }
                reply(id,"ok",true); return;
            case "drivePick":
                driveFolder = q.getString("folder");
                pickerId = id;
                try {
                    startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                        .setType("*/*").putExtra(Intent.EXTRA_ALLOW_MULTIPLE,true),5);
                } catch (RuntimeException e) { reply(id,"error","Couldn't open the Android file picker."); }
                return;
            case "driveCamera":
                photoId = Drive.newId();
                pickerId = id;
                try {
                    Uri photo = Drive.newPhoto(this,photoId);
                    Intent camera = new Intent(android.provider.MediaStore.ACTION_IMAGE_CAPTURE).putExtra(android.provider.MediaStore.EXTRA_OUTPUT,photo);
                    camera.setClipData(android.content.ClipData.newRawUri("",photo));
                    startActivityForResult(camera.addFlags(Intent.FLAG_GRANT_WRITE_URI_PERMISSION | Intent.FLAG_GRANT_READ_URI_PERMISSION),6);
                } catch (RuntimeException | IOException e) { reply(id,"error","Couldn't open a camera app on this phone."); }
                return;
            case "driveTransfers": reply(id,"ok",Drive.transfers()); return;
            case "driveStop": Drive.stop(q.getString("id")); reply(id,"ok",true); return;
            case "driveRetry": Drive.retry(getApplicationContext(),q.getString("id")); reply(id,"ok",true); return;
            case "driveClear": Drive.clear(); reply(id,"ok",true); return;
            case "driveStopFetch": Drive.stopFetching(); reply(id,"ok",true); return;
            case "driveDownload":
                askToNotify();
                Drive.download(getApplicationContext(),q.getJSONArray("items")); reply(id,"ok",true); return;
            case "driveShared":
                java.util.List<Uri> list = new java.util.ArrayList<>(shared);
                String words = sharedText;
                shared.clear(); sharedText = null;
                if (q.optBoolean("cancel")) { reply(id,"ok",0); return; }
                upload(id,list,words,q.getString("folder"));
                return;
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
                        stopStream(); remote = next; Drive.remote = next;
                        reply(id,"ok",next.address()); startStream();
                    });
                } else if (op.startsWith("drive") && !op.startsWith("drive/")) reply(id,"ok",drive(op,q));
                else if (op.startsWith("update")) reply(id,"ok",update(op,q));
                else if (desktop == null) reply(id,"error","Pair your computer in Settings first.");
                else reply(id,"ok",new JSONTokener(desktop.request(op,q.toString())).nextValue());
            } catch (Exception e) { reply(id,"error",explain(e)); }
        });
    }

    /** Newer versions of this app. Each answers with how things are then. */
    private JSONObject update(String op, JSONObject q) throws Exception {
        android.content.Context app = getApplicationContext();
        switch (op) {
            case "updateState": break;
            case "updateLook": Update.look(app,q.optBoolean("asked")); break;
            case "updateSwitch": Update.turn(app,q.getBoolean("on")); break;
            case "updateGet": Update.get(app); break;
            case "updateStop": Update.drop(app); break;
            case "updateInstall": Update.install(app); break;
            default: throw new Remote.Problem("Update OpenClose on this phone.");
        }
        return Update.state(app);
    }

    /** What Drive does on the phone that takes a while. */
    private Object drive(String op, JSONObject q) throws Exception {
        android.content.Context app = getApplicationContext();
        switch (op) {
            case "drivePdf": return Drive.openPdf(app,q.getJSONObject("item"));
            case "driveClosePdf": Drive.closePdf(q.getString("key")); return true;
            case "driveKept": return Drive.kept(app);
            case "driveKeep": Drive.keep(app,q.getJSONObject("item")); return true;
            case "driveUnkeep": Drive.unkeep(app,q.getJSONArray("paths")); return true;
            case "driveMoved": Drive.moved(app,q.getString("from"),q.getString("to")); return true;
            case "driveKeptPage": return new JSONObject(Drive.keptPage(app,q.getString("path")));
            case "driveSendPhoto": Drive.sendPhoto(app,q.getString("id"),q.getString("folder")); return true;
            case "driveSendScan": Drive.sendScan(app,q.getJSONArray("pages"),q.getString("name"),q.getString("folder")); return true;
            case "driveOpen": case "driveSend":
                Intent go = Drive.handOver(app,q.getJSONArray("items"),op.equals("driveSend"));
                runOnUiThread(() -> { if (!isDestroyed()) startActivity(go); });
                return true;
        }
        throw new Remote.Problem("Update OpenClose on this phone.");
    }

    private void upload(int id, java.util.List<Uri> list, String words, String folder) {
        android.content.Context app = getApplicationContext();
        askToNotify();
        io.execute(() -> {
            try {
                for (Uri uri : list) Drive.upload(app,uri,folder);
                if (words != null) {
                    File note = new File(getCacheDir(),Drive.newId()+".txt");
                    try (OutputStream out = new FileOutputStream(note)) { out.write(words.getBytes(java.nio.charset.StandardCharsets.UTF_8)); }
                    Drive.upload(app,note,"Shared text.txt",folder);
                }
                reply(id,"ok",list.size()+(words == null ? 0 : 1));
            } catch (Exception e) { reply(id,"error","Couldn't read these files. Choose them again."); }
        });
    }

    /** Asked once, with the first transfer. Without it everything still works. */
    private void askToNotify() {
        if (android.os.Build.VERSION.SDK_INT < 33 || getPreferences(0).getBoolean("askedToNotify",false)
            || checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) return;
        getPreferences(0).edit().putBoolean("askedToNotify",true).apply();
        requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS},4);
    }

    /** Files another app shares go to Drive, once the user has chosen a folder. */
    @SuppressWarnings("deprecation")
    private void take(Intent intent) {
        String action = intent == null ? null : intent.getAction();
        if (!Intent.ACTION_SEND.equals(action) && !Intent.ACTION_SEND_MULTIPLE.equals(action)
            || (intent.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) return;
        shared.clear(); sharedText = null;
        if (Intent.ACTION_SEND.equals(action)) {
            android.os.Parcelable one = intent.getParcelableExtra(Intent.EXTRA_STREAM);
            if (one instanceof Uri) shared.add((Uri)one);
            else sharedText = intent.getStringExtra(Intent.EXTRA_TEXT);
        } else {
            java.util.ArrayList<android.os.Parcelable> all = intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM);
            if (all != null) for (android.os.Parcelable p : all) if (p instanceof Uri) shared.add((Uri)p);
        }
        // Only what another app may hand over, never a path into this one's own storage.
        shared.removeIf(u -> !"content".equals(u.getScheme()) || String.valueOf(u.getAuthority()).contains(getPackageName()));
        setIntent(new Intent(this,MainActivity.class));
    }

    private void tellShared() {
        int count = shared.size() + (sharedText == null ? 0 : 1);
        if (count > 0) post("shared",count);
    }

    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        take(intent);
        if (port != null) tellShared();
    }

    @Override public void onRequestPermissionsResult(int code, String[] perms, int[] grants) {
        super.onRequestPermissionsResult(code,perms,grants);
        if (code == 3) post("failure", grants.length > 0 && grants[0] == PackageManager.PERMISSION_GRANTED ?
            "Microphone ready. Hold to talk." : "Allow microphone access in Android Settings to dictate.");
        if (code == 7 && pairing != null) {
            try { handle(pairing); } catch (Exception e) { pairing = null; }
        } else if (code == 7) { stopStream(); startStream(); }
    }

    @Override protected void onActivityResult(int code, int result, Intent data) {
        super.onActivityResult(code,result,data);
        if (code == 8) { if (page != null) page.chose(result,data); return; }
        int id = pickerId;
        if (code == 6) {
            String photo = photoId;
            io.execute(() -> {
                try {
                    JSONObject got = result == RESULT_OK ? Drive.photographed(getApplicationContext(),photo) : null;
                    reply(id,"ok",got == null ? false : got);
                } catch (Exception e) { reply(id,"error","The camera app didn't save a photo. Try again."); }
            });
            return;
        }
        if (code == 5) {
            java.util.List<Uri> list = new java.util.ArrayList<>();
            if (result == RESULT_OK && data != null) {
                android.content.ClipData many = data.getClipData();
                if (many != null) for (int i=0;i<many.getItemCount();i++) list.add(many.getItemAt(i).getUri());
                else if (data.getData() != null) list.add(data.getData());
            }
            if (list.isEmpty()) reply(id,"ok",0); else upload(id,list,null,driveFolder);
            return;
        }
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
                    if (e instanceof Remote.Problem || wrongDesktop(e)) return;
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
    @Override protected void onResume() { super.onResume(); resumed=true; if (page != null) page.rest(false); startStream(); askForTheNetwork(); }
    @Override protected void onPause() { resumed=false; if (page != null) page.rest(true); voice.finish(true); stopStream(); super.onPause(); }
    // Going back closes what is open in the page first, and then the app. From
    // Android 13 on that is asked for here, and before it onBackPressed is called.
    private void goBack() { web.evaluateJavascript("window.goBack?.()", v -> {
        if (!"true".equals(v)) moveTaskToBack(true);
    }); }
    @android.annotation.TargetApi(33) private void listenForBack() {
        getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
            android.window.OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::goBack);
    }
    @SuppressWarnings("deprecation")
    @Override public void onBackPressed() { goBack(); }
    @Override protected void onDestroy() {
        if (ReaderService.notifyUI==readerUpdates) ReaderService.notifyUI=null;
        if (Drive.notifyUI==readerUpdates) Drive.notifyUI=null;
        closePage(); stopStream(); voice.close(); io.shutdownNow();
        if (port != null) port.close();
        web.destroy(); super.onDestroy();
    }
}
