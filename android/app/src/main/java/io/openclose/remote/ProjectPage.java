package io.openclose.remote;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.content.Intent;
import android.net.Uri;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.webkit.*;
import android.widget.FrameLayout;
import org.json.JSONObject;
import java.io.*;
import java.net.*;
import java.util.Set;
import java.util.concurrent.*;
import java.util.function.BiConsumer;
import static java.nio.charset.StandardCharsets.ISO_8859_1;

// A web page of a project, run by this phone as if its server were here. It has
// a view of its own, which has no way into the app: no messages, no files, no
// key. What the page asks of localhost goes to the computer, connection by
// connection, and there to the one app or folder the page belongs to.
final class ProjectPage {
    private static final String COOKIE = "openclose_page";
    private final Activity app;
    private final Remote desktop;
    private final BiConsumer<String,Object> tell;
    private final String id, secret, origin;
    private final ServerSocket door;
    final Set<Closeable> open = ConcurrentHashMap.newKeySet();
    private final ExecutorService io = Executors.newCachedThreadPool();
    private WebView view;
    private ValueCallback<Uri[]> files; // what a page's file field waits for
    private volatile String problem; // why the computer refused the last connection
    private boolean failed;
    private String first; // the address to load once the view has its size, which pages look at when they start

    /** Opens the phone's end. Not for the main thread. */
    ProjectPage(Activity app, Remote desktop, String id, int port, BiConsumer<String,Object> tell) throws IOException {
        if (!id.matches("p[0-9]{1,5}|f[0-9a-f]{18}[a-z]{0,8}")) throw new Remote.Problem("Open this page again from its chat.");
        this.app = app; this.desktop = desktop; this.id = id; this.tell = tell;
        // Other apps on this phone can reach localhost too. Only requests that
        // carry this get through.
        byte[] random = new byte[24];
        new java.security.SecureRandom().nextBytes(random);
        secret = android.util.Base64.encodeToString(random,android.util.Base64.URL_SAFE | android.util.Base64.NO_WRAP | android.util.Base64.NO_PADDING);
        // The port the app has on the computer, as pages name it in addresses.
        InetAddress here = InetAddress.getByAddress("localhost",new byte[]{127,0,0,1});
        ServerSocket s;
        try { s = new ServerSocket(port > 1023 && port < 65536 ? port : 0,50,here); }
        catch (IOException taken) { s = new ServerSocket(0,50,here); }
        door = s;
        origin = "http://localhost:" + door.getLocalPort();
        io.execute(this::answer);
    }

    private void answer() {
        while (!door.isClosed()) {
            try {
                Socket s = door.accept();
                open.add(s);
                io.execute(() -> pass(s));
            } catch (IOException | RejectedExecutionException e) { if (door.isClosed()) return; }
        }
    }

    /** One connection of the page, from its first request to its end. */
    private void pass(Socket page) {
        Socket far = null;
        try {
            page.setTcpNoDelay(true);
            byte[] head = head(page.getInputStream(),32768);
            if (head.length == 0) return;
            if (!allowed(new String(head,ISO_8859_1))) {
                page.getOutputStream().write("HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".getBytes(ISO_8859_1));
                return;
            }
            far = desktop.page(id);
            open.add(far);
            if (door.isClosed()) return;
            problem = null;
            Socket to = far;
            to.getOutputStream().write(head);
            io.execute(() -> {
                try { copy(page.getInputStream(),to.getOutputStream()); }
                catch (IOException ignored) { }
                finally { end(to); end(page); }
            });
            copy(far.getInputStream(),page.getOutputStream());
        } catch (Remote.Problem e) { problem = e.getMessage(); }
        catch (IOException | RejectedExecutionException ignored) { }
        finally { end(page); if (far != null) end(far); }
    }

    private boolean allowed(String head) {
        for (String line : head.split("\r\n")) {
            if (!line.regionMatches(true,0,"cookie:",0,7)) continue;
            for (String c : line.substring(7).split(";")) if (c.trim().equals(COOKIE + "=" + secret)) return true;
        }
        return false;
    }

    /** Reads up to the empty line that ends the head, and not a byte more. */
    static byte[] head(InputStream in, int max) throws IOException {
        ByteArrayOutputStream out = new ByteArrayOutputStream(1024);
        for (int end = 0, b; end < 4;) {
            if ((b = in.read()) == -1) {
                if (out.size() == 0) return new byte[0];
                throw new EOFException();
            }
            out.write(b);
            end = b == (end % 2 == 0 ? '\r' : '\n') ? end + 1 : b == '\r' ? 1 : 0;
            if (out.size() > max) throw new IOException();
        }
        return out.toByteArray();
    }

    private static void copy(InputStream in, OutputStream out) throws IOException {
        byte[] chunk = new byte[32768];
        for (int n; (n = in.read(chunk)) != -1;) { out.write(chunk,0,n); out.flush(); }
    }

    private void end(Closeable c) {
        open.remove(c);
        try { c.close(); } catch (IOException ignored) { }
    }

    /** Shows the page in front of the app, where place puts it. */
    @SuppressLint("SetJavaScriptEnabled")
    void show(String path) {
        view = new WebView(app);
        WebSettings s = view.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setMediaPlaybackRequiresUserGesture(true);
        // As browsers do: a page that wasn't made for phones is shown whole.
        s.setUseWideViewPort(true);
        s.setLoadWithOverviewMode(true);
        s.setBuiltInZoomControls(true);
        s.setDisplayZoomControls(false);
        view.setOnApplyWindowInsetsListener((v,insets) -> insets.consumeSystemWindowInsets());
        view.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest q) {
                Uri to = q.getUrl();
                if (mine(to.toString())) return false;
                if (!q.isForMainFrame()) return !"https".equals(to.getScheme());
                // Other websites open in the phone's own browser, once one is tapped.
                if (q.hasGesture() && ("https".equals(to.getScheme()) || "http".equals(to.getScheme()))) {
                    try { app.startActivity(new Intent(Intent.ACTION_VIEW,to).addCategory(Intent.CATEGORY_BROWSABLE)); }
                    catch (RuntimeException ignored) { }
                }
                return true;
            }
            @Override public void onPageStarted(WebView v, String url, android.graphics.Bitmap icon) { failed = false; report(true); }
            @Override public void onPageFinished(WebView v, String url) { if (!failed) report(false); }
            @Override public void doUpdateVisitedHistory(WebView v, String url, boolean again) { if (!failed) report(v.getProgress() < 100); }
            @Override public void onReceivedError(WebView v, WebResourceRequest q, WebResourceError e) { if (q.isForMainFrame()) fail(); }
            @Override public boolean onRenderProcessGone(WebView v, RenderProcessGoneDetail d) { return true; } // the activity starts over
        });
        view.setWebChromeClient(new WebChromeClient() {
            @Override public void onReceivedTitle(WebView v, String title) { if (!failed) report(v.getProgress() < 100); }
            @Override public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> chosen, FileChooserParams p) {
                if (files != null) files.onReceiveValue(null);
                files = chosen;
                try { app.startActivityForResult(p.createIntent(),8); }
                catch (RuntimeException e) { files = null; return false; }
                return true;
            }
        });
        view.setVisibility(View.INVISIBLE); // until it has a place
        view.addOnLayoutChangeListener((v,l,t,r,b,l0,t0,r0,b0) -> v.post(this::begin));
        ((ViewGroup)app.findViewById(android.R.id.content)).addView(view,new FrameLayout.LayoutParams(0,0));
        android.webkit.CookieManager.getInstance().setCookie(origin,COOKIE + "=" + secret + "; Path=/; HttpOnly; SameSite=Strict",ok -> {
            first = origin + (path.startsWith("/") ? path : "/");
            begin();
        });
    }

    private void begin() {
        if (view == null || first == null || view.getWidth() == 0 || view.getHeight() == 0) return;
        view.loadUrl(first);
        first = null;
    }

    private boolean mine(String url) { return url.equals(origin) || url.startsWith(origin + "/"); }

    private void fail() {
        failed = true;
        view.setVisibility(View.INVISIBLE);
        String why = problem;
        send("problem",why == null ? "The page didn't load. Check that your computer is awake and connected, then try again." : why);
    }

    private void report(boolean loading) {
        if (view == null) return;
        String title = view.getTitle(), url = view.getUrl();
        try {
            tell.accept("page",new JSONObject().put("loading",loading).put("title",title == null || title.startsWith("localhost:") ? "" : title)
                .put("path",url != null && mine(url) ? url.substring(origin.length()) : ""));
        } catch (org.json.JSONException ignored) { }
    }

    private void send(String name, String value) {
        try { tell.accept("page",new JSONObject().put(name,value)); } catch (org.json.JSONException ignored) { }
    }

    /** Where the app's own page leaves room for it, in that page's pixels. */
    void place(double x, double y, double width, double height) {
        if (view == null) return;
        float d = app.getResources().getDisplayMetrics().density;
        FrameLayout.LayoutParams at = new FrameLayout.LayoutParams((int)Math.round(width*d),(int)Math.round(height*d));
        at.leftMargin = (int)Math.round(x*d);
        at.topMargin = (int)Math.round(y*d);
        view.setLayoutParams(at);
        if (!failed) view.setVisibility(View.VISIBLE);
    }

    void reload() {
        if (view == null) return;
        failed = false;
        view.reload();
        view.setVisibility(View.VISIBLE);
    }

    boolean back() {
        if (view == null || !view.canGoBack()) return false;
        view.goBack();
        return true;
    }

    void chose(int result, Intent data) {
        if (files != null) files.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(result,data));
        files = null;
    }

    void rest(boolean resting) {
        if (view == null) return;
        if (resting) view.onPause(); else view.onResume();
    }

    void close() {
        if (view != null) {
            ((ViewGroup)view.getParent()).removeView(view);
            view.destroy();
            view = null;
        }
        if (files != null) { files.onReceiveValue(null); files = null; }
        try { door.close(); } catch (IOException ignored) { }
        // Ending an encrypted connection sends a last word, which Android
        // doesn't allow on the main thread.
        io.execute(() -> { for (Closeable c : open) end(c); });
        io.shutdown();
    }
}
