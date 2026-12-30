package io.openclose.remote;

import android.content.*;
import android.graphics.*;
import android.media.MediaDataSource;
import android.media.MediaMetadataRetriever;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.MediaStore;
import android.provider.OpenableColumns;
import android.webkit.MimeTypeMap;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import org.json.*;
import java.io.*;
import java.nio.file.*;
import java.security.*;
import java.util.*;
import java.util.concurrent.*;
import java.util.function.BiConsumer;
import javax.net.ssl.HttpsURLConnection;
import static java.nio.charset.StandardCharsets.UTF_8;

// The phone's side of Drive: files on their way to and from the computer, the
// copies kept on the phone, and what the page can't draw by itself. It is not
// tied to the Activity, so a transfer goes on in the background while
// TransferService keeps the app awake.
final class Drive {
    private Drive() {}
    static volatile Remote remote;
    static volatile BiConsumer<String,Object> notifyUI;
    private static final SecureRandom random = new SecureRandom();

    private static void tell(String type, Object data) {
        BiConsumer<String,Object> ui = notifyUI;
        if (ui != null) ui.accept(type,data);
    }

    static String newId() {
        byte[] b = new byte[9];
        random.nextBytes(b);
        StringBuilder s = new StringBuilder();
        for (byte x : b) s.append(String.format("%02x",x));
        return s.toString();
    }

    private static Remote desktop() throws IOException {
        Remote r = remote;
        if (r == null) throw new Remote.Problem("Pair your computer in Settings first.");
        return r;
    }

    private static String url(String route, String path) { return "/drive/" + route + "?path=" + Uri.encode(path); }

    static String mime(String name) {
        String ext = name.substring(name.lastIndexOf('.')+1).toLowerCase(Locale.ROOT);
        String type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext);
        return type == null ? "application/octet-stream" : type;
    }

    /** A name that is safe as a file on the phone. */
    private static String plain(String name) {
        name = name.replaceAll("[\\\\/:*?\"<>|\\x00-\\x1f]","_");
        return name.isEmpty() || name.equals(".") || name.equals("..") ? "File" : name;
    }

    private static String key(String text) {
        try {
            byte[] d = MessageDigest.getInstance("SHA-256").digest(text.getBytes(UTF_8));
            StringBuilder s = new StringBuilder();
            for (int i=0;i<12;i++) s.append(String.format("%02x",d[i]));
            return s.toString();
        } catch (NoSuchAlgorithmException e) { throw new IllegalStateException(e); }
    }

    // ---------------------------------------------------------------- transfers

    static final class Transfer {
        final String id = newId();
        String wire = newId();         // what the computer knows an upload by
        final boolean up;
        final String name, path;       // the folder it goes to, or the item it comes from
        final Uri source;
        final File file;               // made by the app, and deleted afterwards
        final boolean zip;
        long total = -1, modified;
        volatile long done;
        volatile String state = "waiting", problem = "";
        volatile HttpsURLConnection conn;
        Uri target;
        String stamp;                  // the version of the file a download began with
        Transfer(boolean up, String name, String path, Uri source, File file, boolean zip) {
            this.up=up; this.name=name; this.path=path; this.source=source; this.file=file; this.zip=zip;
        }
        boolean over() { return state.equals("done") || state.equals("failed") || state.equals("stopped"); }
    }
    static final class Stopped extends IOException { }

    private static final LinkedHashMap<String,Transfer> transfers = new LinkedHashMap<>();
    private static final ExecutorService movers = Executors.newFixedThreadPool(2);
    private static long told;

    static JSONArray transfers() {
        JSONArray out = new JSONArray();
        synchronized (transfers) {
            for (Transfer t : transfers.values()) try {
                out.put(new JSONObject().put("id",t.id).put("up",t.up).put("name",t.name).put("path",t.path)
                    .put("done",t.done).put("total",t.total).put("state",t.state).put("problem",t.problem));
            } catch (JSONException ignored) { }
        }
        return out;
    }

    /** How many are left, and how far they are in percent, for the notification. */
    static int[] progress() {
        long done=0, total=0; int left=0;
        synchronized (transfers) {
            for (Transfer t : transfers.values()) {
                if (!t.over()) left++;
                if (t.total>0 && !t.state.equals("stopped") && !t.state.equals("failed")) { done+=t.done; total+=t.total; }
            }
        }
        return new int[]{left, total==0 ? 0 : (int)(100*done/total)};
    }

    private static void changed(boolean now) {
        synchronized (transfers) {
            long t = android.os.SystemClock.elapsedRealtime();
            if (!now && t-told < 300) return;
            told = t;
        }
        tell("transfers",transfers());
        TransferService.update();
    }

    private static void begin(Context app, Transfer t) {
        synchronized (transfers) { transfers.put(t.id,t); }
        try { app.startForegroundService(new Intent(app,TransferService.class)); }
        catch (RuntimeException ignored) { /* It still runs while the app is open. */ }
        changed(true);
        movers.execute(() -> {
            if (t.over()) return;
            t.state = "running";
            changed(true);
            try {
                if (t.up) send(app,t); else receive(app,t);
                t.state = "done";
            } catch (Stopped e) { t.state = "stopped"; }
            catch (Exception e) {
                t.problem = e instanceof Remote.Problem ? e.getMessage() : e instanceof SecurityException || e instanceof FileNotFoundException ?
                    "Android no longer lets OpenClose read this file. Choose it again." : "The connection to your computer was lost. Try again when it is back.";
                t.state = "failed";
            }
            if (t.state.equals("stopped")) giveUp(app,t);
            if (t.file != null && !t.state.equals("failed")) t.file.delete();
            changed(true);
        });
    }

    private static void giveUp(Context app, Transfer t) {
        try {
            if (t.up) desktop().request("drive/cancel",new JSONObject().put("id",t.wire).toString());
            else if (t.target != null) app.getContentResolver().delete(t.target,null,null);
        } catch (Exception ignored) { /* The computer clears it up after a week. */ }
    }

    static void stop(String id) {
        Transfer t;
        synchronized (transfers) { t = transfers.get(id); }
        if (t == null) return;
        boolean started = !t.state.equals("waiting");
        if (!t.over()) t.state = "stopped";
        HttpsURLConnection c = t.conn;
        if (started && c != null) new Thread(c::disconnect).start();
        changed(true);
    }

    static void retry(Context app, String id) {
        Transfer t;
        synchronized (transfers) {
            t = transfers.get(id);
            if (t == null || !t.state.equals("failed")) return;
            transfers.remove(id);
            t.state = "waiting"; t.problem = "";
        }
        begin(app,t);
    }

    /** Takes what is finished off the list. */
    static void clear() {
        synchronized (transfers) { transfers.values().removeIf(Transfer::over); }
        changed(true);
    }

    static void stopAll() {
        List<String> ids;
        synchronized (transfers) { ids = new ArrayList<>(transfers.keySet()); }
        for (String id : ids) stop(id);
        clear();
    }

    static void upload(Context app, Uri uri, String folder) {
        String name = "File";
        long size = -1, modified = 0;
        try (android.database.Cursor c = app.getContentResolver().query(uri,null,null,null,null)) {
            if (c != null && c.moveToFirst()) {
                int n = c.getColumnIndex(OpenableColumns.DISPLAY_NAME), s = c.getColumnIndex(OpenableColumns.SIZE), m = c.getColumnIndex("last_modified");
                if (n >= 0 && !c.isNull(n)) name = c.getString(n);
                if (s >= 0 && !c.isNull(s)) size = c.getLong(s);
                if (m >= 0 && !c.isNull(m)) modified = c.getLong(m);
            }
        } catch (RuntimeException ignored) { /* Some apps answer only for the file itself. */ }
        if (name.equals("File") && uri.getLastPathSegment() != null) name = plain(uri.getLastPathSegment());
        Transfer t = new Transfer(true,name,folder,uri,null,false);
        t.total = size > 0 ? size : -1;
        t.modified = modified > 0 ? modified : System.currentTimeMillis();
        begin(app,t);
    }

    /** Uploads a file the app made, such as a scan. */
    static void upload(Context app, File file, String name, String folder) {
        Transfer t = new Transfer(true,name,folder,null,file,false);
        t.total = file.length();
        t.modified = System.currentTimeMillis();
        begin(app,t);
    }

    private static final int TRIES = 8;
    /** Waits before trying again, longer each time. */
    private static void rest(Transfer t, int failures) throws IOException {
        for (long until = System.currentTimeMillis()+Math.min(30,1L<<failures)*1000; System.currentTimeMillis()<until;) {
            if (t.state.equals("stopped")) throw new Stopped();
            try { Thread.sleep(200); } catch (InterruptedException e) { throw new Stopped(); }
        }
    }

    private static void send(Context app, Transfer t) throws Exception {
        long at = 0;
        for (int failures = 0;;) {
            if (t.state.equals("stopped")) throw new Stopped();
            Remote desktop = desktop();
            HttpsURLConnection c = null;
            long began = at;
            boolean odd = false; // the file isn't as long as Android said
            try {
                if (failures > 0) at = began = t.done = new JSONObject(desktop.request("drive/arrived",new JSONObject().put("id",t.wire).toString())).getLong("at");
                InputStream opened = t.file != null ? new FileInputStream(t.file) : app.getContentResolver().openInputStream(t.source);
                if (opened == null) throw new FileNotFoundException();
                try (InputStream in = opened) {
                    skip(in,at);
                    c = desktop.connect("/drive/upload?id="+t.wire+"&at="+at+"&size="+t.total+"&modified="+t.modified+
                        "&path="+Uri.encode(t.path)+"&name="+Uri.encode(t.name));
                    t.conn = c;
                    c.setDoOutput(true);
                    c.setReadTimeout(120000); // the computer writes everything to its disk before it answers
                    if (t.total >= 0) c.setFixedLengthStreamingMode(t.total-at); else c.setChunkedStreamingMode(256*1024);
                    try (OutputStream out = c.getOutputStream()) {
                        byte[] chunk = new byte[128*1024];
                        for (int n; (n = in.read(chunk)) != -1;) {
                            if (t.state.equals("stopped")) throw new Stopped();
                            if (t.total >= 0 && at+n > t.total) { odd = true; break; }
                            out.write(chunk,0,n);
                            at += n; t.done = at;
                            changed(false);
                        }
                        odd |= t.total >= 0 && at < t.total;
                    } catch (IOException e) { if (!odd) throw e; }
                }
                if (odd) {
                    if (t.total < 0) throw new FileNotFoundException();
                    giveUp(app,t);
                    t.wire = newId(); t.total = -1; at = t.done = 0;
                    continue;
                }
                JSONObject answer = new JSONObject(Remote.response(c));
                if (answer.has("item")) { t.done = Math.max(t.done,t.total); return; }
                at = t.done = answer.getLong("at");
                if (++failures > TRIES) throw new IOException();
            } catch (Remote.Problem | FileNotFoundException | SecurityException | Stopped e) { throw e; }
            catch (IOException e) {
                if (t.state.equals("stopped")) throw new Stopped();
                if (at-began > 1<<20) failures = 0; // it does get somewhere
                if (++failures > TRIES) throw e;
                rest(t,failures);
            } finally { t.conn = null; if (c != null) c.disconnect(); }
        }
    }

    private static void skip(InputStream in, long count) throws IOException {
        while (count > 0) {
            long n = in.skip(count);
            if (n <= 0) { if (in.read() < 0) throw new EOFException(); n = 1; }
            count -= n;
        }
    }

    /** Saves items in the phone's Downloads folder. A folder arrives as a zip. */
    static void download(Context app, JSONArray items) throws JSONException {
        for (int i=0;i<items.length();i++) {
            JSONObject it = items.getJSONObject(i);
            boolean dir = it.optBoolean("dir");
            Transfer t = new Transfer(false,plain(it.getString("name"))+(dir?".zip":""),it.getString("path"),null,null,dir);
            t.total = dir ? -1 : it.getLong("size");
            begin(app,t);
        }
    }

    private static void receive(Context app, Transfer t) throws Exception {
        ContentResolver files = app.getContentResolver();
        if (t.target == null) {
            ContentValues v = new ContentValues();
            v.put(MediaStore.MediaColumns.DISPLAY_NAME,t.name);
            v.put(MediaStore.MediaColumns.MIME_TYPE,mime(t.name));
            v.put(MediaStore.MediaColumns.RELATIVE_PATH,android.os.Environment.DIRECTORY_DOWNLOADS);
            v.put(MediaStore.MediaColumns.IS_PENDING,1);
            t.target = files.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI,v);
            if (t.target == null) throw new Remote.Problem("Your phone couldn't make this file. Free some storage and try again.");
        }
        try (ParcelFileDescriptor fd = files.openFileDescriptor(t.target,"rw"); FileOutputStream out = new FileOutputStream(fd.getFileDescriptor())) {
            pull(url(t.zip?"zip":"file",t.path),t,out,!t.zip);
            out.getFD().sync();
        }
        ContentValues v = new ContentValues();
        v.put(MediaStore.MediaColumns.IS_PENDING,0);
        files.update(t.target,v,null,null);
    }

    /** Downloads to a file and goes on where it was when the connection drops. */
    private static void pull(String url, Transfer t, FileOutputStream out, boolean parts) throws IOException {
        for (int failures = 0;;) {
            if (t.state.equals("stopped")) throw new Stopped();
            HttpsURLConnection c = null;
            long began = t.done;
            try {
                c = desktop().connect(url);
                t.conn = c;
                if (parts && t.done > 0 && t.stamp != null) {
                    c.setRequestProperty("Range","bytes="+t.done+"-");
                    c.setRequestProperty("If-Range",t.stamp);
                }
                int status = c.getResponseCode();
                InputStream body;
                if (status == 206) body = c.getInputStream();
                else {
                    body = Remote.checked(c);
                    t.done = began = 0;
                    t.stamp = c.getHeaderField("Last-Modified");
                    if (c.getContentLengthLong() >= 0) t.total = c.getContentLengthLong();
                }
                out.getChannel().truncate(t.done).position(t.done);
                try (InputStream in = body) {
                    byte[] chunk = new byte[128*1024];
                    for (int n; (n = in.read(chunk)) != -1;) {
                        if (t.state.equals("stopped")) throw new Stopped();
                        try { out.write(chunk,0,n); }
                        catch (IOException e) { throw new Remote.Problem("Your phone's storage is full. Free some space and try again."); }
                        t.done += n;
                        changed(false);
                    }
                }
                if (parts && t.total >= 0 && t.done < t.total) throw new EOFException();
                t.total = t.done;
                return;
            } catch (Remote.Problem | Stopped e) { throw e; }
            catch (IOException e) {
                if (t.state.equals("stopped")) throw new Stopped();
                if (t.done-began > 1<<20) failures = 0;
                if (++failures > TRIES) throw e;
                rest(t,failures);
            } finally { t.conn = null; if (c != null) c.disconnect(); }
        }
    }

    // ---------------------------------------------------------------- copies on the phone

    // Files the user keeps for when the computer can't be reached. Each has a
    // folder with a random name, so a rename on the computer changes only the
    // list. Files that were only looked at are in the cache, which Android may
    // empty.
    private static File keptDir(Context app) { return new File(app.getFilesDir(),"kept"); }
    private static JSONObject kept;

    private static synchronized JSONObject keptList(Context app) {
        if (kept == null) {
            try { kept = new JSONObject(new String(Files.readAllBytes(new File(keptDir(app),"list.json").toPath()),UTF_8)); }
            catch (Exception e) { kept = new JSONObject(); }
        }
        return kept;
    }

    private static synchronized void saveKept(Context app) throws IOException {
        File dir = keptDir(app), tmp = new File(dir,"list.tmp");
        dir.mkdirs();
        Files.write(tmp.toPath(),keptList(app).toString().getBytes(UTF_8));
        Files.move(tmp.toPath(),new File(dir,"list.json").toPath(),StandardCopyOption.REPLACE_EXISTING,StandardCopyOption.ATOMIC_MOVE);
    }

    static synchronized JSONArray kept(Context app) throws JSONException {
        JSONArray out = new JSONArray();
        JSONObject list = keptList(app);
        for (Iterator<String> i = list.keys(); i.hasNext();) out.put(list.getJSONObject(i.next()).getJSONObject("item"));
        return out;
    }

    /** The kept copy of a file, or nothing. With modified it has to be that version. */
    private static synchronized File keptFile(Context app, String path, long modified) {
        JSONObject k = keptList(app).optJSONObject(path);
        if (k == null || modified > 0 && k.optJSONObject("item").optLong("modified") != modified) return null;
        File f = new File(keptDir(app),k.optString("box")+"/"+plain(k.optJSONObject("item").optString("name")));
        return f.isFile() ? f : null;
    }

    static void keep(Context app, JSONObject item) throws Exception {
        String path = item.getString("path"), box = newId();
        File dir = new File(keptDir(app),box);
        if (!dir.mkdirs()) throw new Remote.Problem("Your phone's storage is full. Free some space and try again.");
        boolean ok = false;
        try {
            fetch(app,item,new File(dir,plain(item.getString("name"))));
            String shape = item.optString("kind");
            if (shape.matches("text|code|document|sheet|slides|other"))
                Files.write(new File(dir,".page").toPath(),desktop().request("drive/page",new JSONObject().put("path",path).toString()).getBytes(UTF_8));
            String old;
            synchronized (Drive.class) {
                JSONObject before = keptList(app).optJSONObject(path);
                old = before == null ? null : before.getString("box");
                keptList(app).put(path,new JSONObject().put("box",box).put("item",item));
                saveKept(app);
            }
            ok = true;
            if (old != null) wipe(new File(keptDir(app),old));
        } finally { if (!ok) wipe(dir); }
    }

    static void unkeep(Context app, JSONArray paths) throws Exception {
        List<String> boxes = new ArrayList<>();
        synchronized (Drive.class) {
            for (int i=0;i<paths.length();i++) {
                Object gone = keptList(app).remove(paths.getString(i));
                if (gone instanceof JSONObject) boxes.add(((JSONObject)gone).getString("box"));
            }
            saveKept(app);
        }
        for (String box : boxes) wipe(new File(keptDir(app),box));
    }

    /** Follows an item that got another path, with everything in it. */
    static synchronized void moved(Context app, String from, String to) throws Exception {
        JSONObject list = keptList(app);
        List<String> all = new ArrayList<>();
        list.keys().forEachRemaining(all::add);
        for (String path : all) {
            if (!path.equals(from) && !path.startsWith(from+"/")) continue;
            JSONObject k = (JSONObject)list.remove(path);
            String now = to + path.substring(from.length());
            String name = now.substring(now.lastIndexOf('/')+1), before = k.getJSONObject("item").getString("name");
            File dir = new File(keptDir(app),k.getString("box"));
            if (!name.equals(before)) new File(dir,plain(before)).renameTo(new File(dir,plain(name)));
            k.getJSONObject("item").put("path",now).put("name",name);
            list.put(now,k);
        }
        saveKept(app);
    }

    /** A document as it was when it was kept. */
    static String keptPage(Context app, String path) throws IOException {
        File f = keptFile(app,path,0);
        File page = f == null ? null : new File(f.getParentFile(),".page");
        if (page == null || !page.isFile()) throw new Remote.Problem("This file isn't on your phone. Reconnect to your computer to open it.");
        return new String(Files.readAllBytes(page.toPath()),UTF_8);
    }

    private static void wipe(File f) {
        File[] in = f.listFiles();
        if (in != null) for (File x : in) wipe(x);
        f.delete();
    }

    /** Forgets everything that came from a computer. */
    static void forget(Context app) {
        stopAll();
        synchronized (Drive.class) { kept = new JSONObject(); wipe(keptDir(app)); }
        closePdf(null);
        wipe(cache(app)); wipe(scans(app));
    }

    private static File cache(Context app) { return new File(app.getCacheDir(),"drive"); }

    /** Keeps the cache from growing, oldest first. */
    static void tidy(Context app) {
        wipe(scans(app));
        List<File> boxes = new ArrayList<>();
        File[] all = cache(app).listFiles();
        if (all != null) boxes.addAll(Arrays.asList(all));
        boxes.sort(Comparator.comparingLong(File::lastModified).reversed());
        long sum = 0;
        for (File box : boxes) {
            File[] in = box.isDirectory() ? box.listFiles() : new File[]{box};
            if (in != null) for (File f : in) sum += f.length();
            if (sum > 600L<<20) wipe(box);
        }
    }

    private static volatile Transfer fetching;
    static void stopFetching() {
        Transfer t = fetching;
        if (t == null) return;
        t.state = "stopped";
        HttpsURLConnection c = t.conn;
        if (c != null) new Thread(c::disconnect).start();
    }

    private static void fetch(Context app, JSONObject item, File to) throws Exception {
        Transfer t = new Transfer(false,item.getString("name"),item.getString("path"),null,to,false);
        t.total = item.optLong("size",-1);
        t.state = "running";
        fetching = t;
        File part = new File(to.getPath()+".part");
        // The page shows how far it is.
        ScheduledExecutorService clock = Executors.newSingleThreadScheduledExecutor();
        clock.scheduleAtFixedRate(() -> {
            try { tell("fetch",new JSONObject().put("path",t.path).put("done",t.done).put("total",t.total)); } catch (JSONException ignored) { }
        },400,300,TimeUnit.MILLISECONDS);
        try (FileOutputStream out = new FileOutputStream(part)) {
            pull(url("file",t.path),t,out,true);
        } catch (Stopped e) { part.delete(); throw new Remote.Problem("Stopped."); }
        catch (IOException e) { part.delete(); throw e; }
        finally { clock.shutdownNow(); if (fetching == t) fetching = null; }
        if (!part.renameTo(to)) throw new Remote.Problem("Your phone couldn't save this file. Free some storage and try again.");
    }

    /** This version of a file on the phone, fetched if it isn't here yet. */
    static File ready(Context app, JSONObject item) throws Exception {
        String path = item.getString("path");
        File f = keptFile(app,path,item.optLong("modified"));
        if (f != null) return f;
        File box = new File(cache(app),key(path+"\n"+item.optLong("modified")+"\n"+item.optLong("size")));
        f = new File(box,plain(item.getString("name")));
        if (f.isFile()) { box.setLastModified(System.currentTimeMillis()); return f; }
        box.mkdirs();
        try { fetch(app,item,f); }
        catch (Remote.Problem e) { throw e; }
        catch (IOException e) {
            File old = keptFile(app,path,0); // better than nothing without a connection
            if (old != null) return old;
            throw e;
        }
        return f;
    }

    /** Hands files to another app, to open or to send on. */
    static Intent handOver(Context app, JSONArray items, boolean send) throws Exception {
        ArrayList<Uri> uris = new ArrayList<>();
        String type = null;
        for (int i=0;i<items.length();i++) {
            File f = ready(app,items.getJSONObject(i));
            File box = f.getParentFile();
            if (!box.getParentFile().equals(cache(app))) { // other apps are only shown the cache
                File copy = new File(cache(app),key(f.getPath()+f.lastModified())+"/"+f.getName());
                if (!copy.isFile()) { copy.getParentFile().mkdirs(); Files.copy(f.toPath(),copy.toPath(),StandardCopyOption.REPLACE_EXISTING); }
                f = copy; box = f.getParentFile();
            }
            uris.add(SharedFiles.uri("drive/"+box.getName()+"/"+f.getName()));
            String t = mime(f.getName());
            type = type == null || type.equals(t) ? t : "*/*";
        }
        Intent go;
        if (!send) go = new Intent(Intent.ACTION_VIEW).setDataAndType(uris.get(0),type);
        else if (uris.size() == 1) go = new Intent(Intent.ACTION_SEND).setType(type).putExtra(Intent.EXTRA_STREAM,uris.get(0));
        else go = new Intent(Intent.ACTION_SEND_MULTIPLE).setType(type).putParcelableArrayListExtra(Intent.EXTRA_STREAM,uris);
        ClipData clip = ClipData.newRawUri("",uris.get(0));
        for (int i=1;i<uris.size();i++) clip.addItem(new ClipData.Item(uris.get(i)));
        go.setClipData(clip);
        go.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
        // The file is in Drive already, so this app is no place to share it to.
        return Intent.createChooser(go,null).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            .putExtra(Intent.EXTRA_EXCLUDE_COMPONENTS,new ComponentName[]{new ComponentName(app,MainActivity.class)});
    }

    // ---------------------------------------------------------------- what the page asks for by address

    static WebResourceResponse serve(Context app, WebResourceRequest req) {
        Uri u = req.getUrl();
        String path = u.getQueryParameter("path"), v = u.getQueryParameter("v");
        long modified = v != null && v.matches("[0-9]{1,15}") ? Long.parseLong(v) : 0;
        try {
            switch (String.valueOf(u.getPath())) {
                case "/drive/small": return answer("image/jpeg",new FileInputStream(small(app,path,modified,u.getQueryParameter("kind"))));
                case "/drive/file": return media(app,path,modified,req.getRequestHeaders());
                case "/drive/view": return answer("image/jpeg",new FileInputStream(converted(app,path,modified,Long.parseLong(u.getQueryParameter("size")))));
                case "/drive/part":
                    return answer("image/jpeg",Remote.checked(desktop().connect(url("picture",path)+"&part="+Uri.encode(u.getQueryParameter("part")))));
                case "/drive/pdf":
                    return answer("image/jpeg",new ByteArrayInputStream(pdfPage(u.getQueryParameter("key"),
                        Integer.parseInt(u.getQueryParameter("n")),Integer.parseInt(u.getQueryParameter("w")))));
                case "/drive/scan": return answer("image/jpeg",new FileInputStream(scan(app,u.getQueryParameter("id"))));
            }
        } catch (Exception | OutOfMemoryError ignored) { }
        return new WebResourceResponse("text/plain","utf-8",404,"Not found",Map.of("Cache-Control","no-store"),new ByteArrayInputStream(new byte[0]));
    }

    private static WebResourceResponse answer(String type, InputStream in) {
        return new WebResourceResponse(type,null,200,"OK",Map.of("Cache-Control","max-age=600"),in);
    }

    private static final Semaphore frames = new Semaphore(2);

    private static File small(Context app, String path, long modified, String kind) throws Exception {
        File f = new File(cache(app),"small-"+key(path+"\n"+modified)+".jpg");
        if (f.isFile()) return f;
        f.getParentFile().mkdirs();
        File tmp = new File(f.getPath()+"."+newId());
        try {
            if ("video".equals(kind)) {
                frames.acquire();
                Bitmap b;
                try (MediaMetadataRetriever r = new MediaMetadataRetriever(); Ranges data = new Ranges(path)) {
                    r.setDataSource(data);
                    b = r.getScaledFrameAtTime(-1,MediaMetadataRetriever.OPTION_CLOSEST_SYNC,400,400);
                } finally { frames.release(); }
                if (b == null) throw new IOException();
                save(b,tmp,80);
            } else if (path.toLowerCase(Locale.ROOT).matches(".*[.](heic|heif|avif)")) {
                frames.acquire();
                try (InputStream in = Remote.checked(desktop().connect(url("file",path)))) {
                    save(decode(ImageDecoder.createSource(java.nio.ByteBuffer.wrap(Remote.read(in,40<<20))),400),tmp,80);
                } finally { frames.release(); }
            } else {
                try (InputStream in = Remote.checked(desktop().connect(url("small",path))); OutputStream out = new FileOutputStream(tmp)) { Remote.copy(in,out); }
            }
            if (!tmp.renameTo(f)) throw new IOException();
        } catch (IOException e) {
            File here = "image".equals(kind) ? keptFile(app,path,0) : null;
            if (here == null) throw e;
            save(decode(ImageDecoder.createSource(here),400),tmp,80);
            tmp.renameTo(f);
        } finally { tmp.delete(); }
        return f;
    }

    /** Reads a video on the computer piece by piece, to find one frame of it. */
    private static final class Ranges extends MediaDataSource implements AutoCloseable {
        private final String path;
        private byte[] block = new byte[0];
        private long from, size = -1;
        Ranges(String path) { this.path = path; }
        private void load(long at) throws IOException {
            HttpsURLConnection c = desktop().connect(url("file",path));
            c.setRequestProperty("Range","bytes="+at+"-"+(at+(512<<10)-1));
            if (c.getResponseCode() != 206) { c.disconnect(); throw new IOException(); }
            String range = c.getHeaderField("Content-Range");
            size = Long.parseLong(range.substring(range.indexOf('/')+1));
            try (InputStream in = c.getInputStream()) { block = Remote.read(in,512<<10); }
            from = at;
        }
        @Override public synchronized int readAt(long at, byte[] to, int offset, int count) throws IOException {
            if (size >= 0 && at >= size) return -1;
            if (at < from || at >= from+block.length) load(at);
            int n = (int)Math.min(count,from+block.length-at);
            if (n <= 0) return -1;
            System.arraycopy(block,(int)(at-from),to,offset,n);
            return n;
        }
        @Override public synchronized long getSize() throws IOException { if (size < 0) load(0); return size; }
        @Override public void close() { }
    }

    /** Pictures, videos and sound. Nothing else is given to the page as it is. */
    private static WebResourceResponse media(Context app, String path, long modified, Map<String,String> head) throws IOException {
        String type = null;
        long size;
        File here = keptFile(app,path,modified);
        if (here == null) {
            try {
                HttpsURLConnection c = desktop().connect(url("file",path));
                c.setRequestMethod("HEAD");
                try {
                    if (c.getResponseCode() != 200) throw new Remote.Problem("gone");
                    type = c.getContentType();
                    size = c.getContentLengthLong();
                } finally { c.disconnect(); }
            } catch (Remote.Problem e) { throw e; }
            catch (IOException e) { if ((here = keptFile(app,path,0)) == null) throw e; size = here.length(); }
        } else size = here.length();
        if (here != null) type = mime(path);
        if (type == null || !type.matches("(image|video|audio)/[a-z0-9.+-]+")) throw new IOException();
        String range = null;
        for (Map.Entry<String,String> h : head.entrySet()) if (h.getKey().equalsIgnoreCase("Range")) range = h.getValue();
        Map<String,String> out = new HashMap<>();
        out.put("Accept-Ranges","bytes");
        out.put("Cache-Control","no-store");
        out.put("X-Content-Type-Options","nosniff");
        // The WebView itself skips to where a range starts, so the stream is
        // always the whole file, and only opened where it is read.
        InputStream body = new Whole(path,here,size);
        java.util.regex.Matcher m = range == null ? null : java.util.regex.Pattern.compile("bytes=([0-9]{1,15})-([0-9]{0,15})").matcher(range);
        if (m == null || !m.matches() || Long.parseLong(m.group(1)) >= size) {
            out.put("Content-Length",""+size);
            return new WebResourceResponse(type,null,200,"OK",out,body);
        }
        long first = Long.parseLong(m.group(1)), last = m.group(2).isEmpty() ? size-1 : Math.min(size-1,Long.parseLong(m.group(2)));
        out.put("Content-Range","bytes "+first+"-"+last+"/"+size);
        out.put("Content-Length",""+(last-first+1));
        return new WebResourceResponse(type,null,206,"Partial Content",out,body);
    }

    private static final class Whole extends InputStream {
        private final String path;
        private final File here;
        private final long size;
        private long at;
        private InputStream in;
        private HttpsURLConnection conn;
        Whole(String path, File here, long size) { this.path=path; this.here=here; this.size=size; }
        private void open() throws IOException {
            if (in != null) return;
            if (here != null) { in = new FileInputStream(here); Drive.skip(in,at); return; }
            conn = desktop().connect(url("file",path));
            if (at > 0) conn.setRequestProperty("Range","bytes="+at+"-");
            if (conn.getResponseCode() != (at > 0 ? 206 : 200)) throw new IOException();
            in = conn.getInputStream();
        }
        @Override public int available() { return (int)Math.min(Integer.MAX_VALUE,size-at); }
        @Override public long skip(long n) throws IOException {
            n = Math.max(0,Math.min(n,size-at));
            if (in != null) Drive.skip(in,n);
            at += n;
            return n;
        }
        @Override public int read() throws IOException { byte[] b = new byte[1]; return read(b,0,1) < 0 ? -1 : b[0]&255; }
        @Override public int read(byte[] b, int off, int len) throws IOException {
            if (at >= size) return -1;
            open();
            int n = in.read(b,off,len);
            if (n > 0) at += n;
            return n;
        }
        @Override public void close() throws IOException { if (conn != null) conn.disconnect(); else if (in != null) in.close(); }
    }

    private static Bitmap decode(ImageDecoder.Source source, int side) throws IOException {
        return ImageDecoder.decodeBitmap(source,(d,info,s) -> {
            int w = info.getSize().getWidth(), h = info.getSize().getHeight();
            double by = Math.min(1,(double)side/Math.max(w,h));
            d.setTargetSize(Math.max(1,(int)(w*by)),Math.max(1,(int)(h*by)));
            d.setAllocator(ImageDecoder.ALLOCATOR_SOFTWARE);
        });
    }

    private static void save(Bitmap b, File to, int quality) throws IOException {
        try (OutputStream out = new FileOutputStream(to)) { if (!b.compress(Bitmap.CompressFormat.JPEG,quality,out)) throw new IOException(); }
        finally { b.recycle(); }
    }

    /** Photos in a format that Android reads and the WebView doesn't. */
    private static File converted(Context app, String path, long modified, long size) throws Exception {
        File f = new File(cache(app),"view-"+key(path+"\n"+modified)+".jpg");
        if (f.isFile()) return f;
        File from = ready(app,new JSONObject().put("path",path).put("name",path.substring(path.lastIndexOf('/')+1)).put("modified",modified).put("size",size));
        File tmp = new File(f.getPath()+"."+newId());
        save(decode(ImageDecoder.createSource(from),3200),tmp,92);
        if (!tmp.renameTo(f)) throw new IOException();
        return f;
    }

    // ---------------------------------------------------------------- PDF

    private static final Object paper = new Object(); // Android draws one page at a time
    private static android.graphics.pdf.PdfRenderer pdf;
    private static ParcelFileDescriptor pdfFile;
    private static String pdfKey = "";

    /** Closes this document, or any when key is null. A page that closes late
     *  must not take the next document with it. */
    static void closePdf(String key) {
        synchronized (paper) {
            if (key != null && !key.equals(pdfKey)) return;
            if (pdf != null) pdf.close();
            pdf = null; pdfKey = "";
        }
    }

    static JSONObject openPdf(Context app, JSONObject item) throws Exception {
        File f = ready(app,item);
        synchronized (paper) {
            closePdf(null);
            pdfFile = ParcelFileDescriptor.open(f,ParcelFileDescriptor.MODE_READ_ONLY);
            try { pdf = new android.graphics.pdf.PdfRenderer(pdfFile); }
            catch (SecurityException e) { pdfFile.close(); throw new Remote.Problem("This PDF is locked with a password. Use Open with to read it in another app."); }
            catch (IOException e) { pdfFile.close(); throw new Remote.Problem("This PDF is damaged or can't be shown here. Use Open with to try another app."); }
            pdfKey = newId();
            JSONArray pages = new JSONArray();
            int w = 612, h = 792;
            for (int i=0;i<pdf.getPageCount();i++) {
                if (i < 2000) try (android.graphics.pdf.PdfRenderer.Page p = pdf.openPage(i)) { w = p.getWidth(); h = p.getHeight(); }
                catch (RuntimeException ignored) { /* A damaged page stays blank. */ }
                pages.put(new JSONArray().put(w).put(h));
            }
            return new JSONObject().put("key",pdfKey).put("pages",pages);
        }
    }

    private static byte[] pdfPage(String key, int n, int width) throws IOException {
        Bitmap b;
        synchronized (paper) {
            if (pdf == null || !pdfKey.equals(key)) throw new IOException();
            try (android.graphics.pdf.PdfRenderer.Page p = pdf.openPage(n)) {
                double by = (double)Math.max(100,Math.min(3200,width))/p.getWidth();
                by = Math.min(by,Math.sqrt(16e6/((double)p.getWidth()*p.getHeight())));
                b = Bitmap.createBitmap(Math.max(1,(int)(p.getWidth()*by)),Math.max(1,(int)(p.getHeight()*by)),Bitmap.Config.ARGB_8888);
                b.eraseColor(Color.WHITE);
                p.render(b,null,null,android.graphics.pdf.PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY);
            }
        }
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        b.compress(Bitmap.CompressFormat.JPEG,90,out);
        b.recycle();
        return out.toByteArray();
    }

    // ---------------------------------------------------------------- scanning

    private static File scans(Context app) { return new File(app.getCacheDir(),"scan"); }

    private static File scan(Context app, String id) throws IOException {
        if (id == null || !id.matches("[0-9a-f]{18}")) throw new IOException();
        return new File(scans(app),id+".jpg");
    }

    /** Where the camera app puts a new picture. */
    static Uri newPhoto(Context app, String id) throws IOException {
        scans(app).mkdirs();
        scan(app,id).createNewFile();
        return SharedFiles.uri("scan/"+id+".jpg");
    }

    static JSONObject photographed(Context app, String id) throws Exception {
        File f = scan(app,id);
        if (f.length() == 0) { f.delete(); return null; }
        BitmapFactory.Options o = new BitmapFactory.Options();
        o.inJustDecodeBounds = true;
        BitmapFactory.decodeFile(f.getPath(),o);
        int turn = new android.media.ExifInterface(f.getPath()).getAttributeInt(android.media.ExifInterface.TAG_ORIENTATION,1);
        boolean side = turn >= 5;
        return new JSONObject().put("id",id).put("w",side?o.outHeight:o.outWidth).put("h",side?o.outWidth:o.outHeight);
    }

    /** Uploads a photo as the camera made it. */
    static void sendPhoto(Context app, String id, String folder) throws IOException {
        String name = "Photo "+new java.text.SimpleDateFormat("yyyy-MM-dd HH.mm.ss",Locale.US).format(new Date())+".jpg";
        upload(app,scan(app,id),name,folder);
    }

    /** Makes a PDF of photographed pages. Each has the corners of the paper in
     *  the photo, from 0 to 1, which are pulled straight. */
    static void sendScan(Context app, JSONArray pages, String name, String folder) throws Exception {
        List<byte[]> pictures = new ArrayList<>();
        List<int[]> sizes = new ArrayList<>();
        for (int i=0;i<pages.length();i++) {
            JSONObject p = pages.getJSONObject(i);
            Bitmap photo = decode(ImageDecoder.createSource(scan(app,p.getString("id"))),2800);
            Bitmap flat = flatten(photo,p.getJSONArray("corners"),p.optInt("turn"));
            photo.recycle();
            if (p.optBoolean("clean",true)) clean(flat);
            sizes.add(new int[]{flat.getWidth(),flat.getHeight()});
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            flat.compress(Bitmap.CompressFormat.JPEG,82,out);
            flat.recycle();
            pictures.add(out.toByteArray());
        }
        File f = new File(scans(app),newId()+".pdf");
        try (OutputStream out = new BufferedOutputStream(new FileOutputStream(f))) { writePdf(out,pictures,sizes); }
        for (int i=0;i<pages.length();i++) scan(app,pages.getJSONObject(i).getString("id")).delete();
        upload(app,f,plain(name),folder);
    }

    private static Bitmap flatten(Bitmap photo, JSONArray corners, int turn) throws JSONException {
        float[] from = new float[8];
        for (int i=0;i<8;i++) from[i] = (float)Math.max(0,Math.min(1,corners.getDouble(i)))*(i%2==0 ? photo.getWidth() : photo.getHeight());
        double across = Math.max(Math.hypot(from[2]-from[0],from[3]-from[1]),Math.hypot(from[4]-from[6],from[5]-from[7]));
        double down = Math.max(Math.hypot(from[6]-from[0],from[7]-from[1]),Math.hypot(from[4]-from[2],from[5]-from[3]));
        double by = Math.min(1,2200/Math.max(across,down));
        int w = Math.max(50,(int)(across*by)), h = Math.max(50,(int)(down*by));
        float[] to = {0,0,w,0,w,h,0,h};
        Matrix m = new Matrix();
        if (!m.setPolyToPoly(from,0,to,0,4)) m.setScale((float)w/photo.getWidth(),(float)h/photo.getHeight());
        turn &= 3;
        if (turn == 1) { m.postRotate(90); m.postTranslate(h,0); }
        else if (turn == 2) { m.postRotate(180); m.postTranslate(w,h); }
        else if (turn == 3) { m.postRotate(270); m.postTranslate(0,w); }
        Bitmap out = Bitmap.createBitmap(turn%2==1?h:w,turn%2==1?w:h,Bitmap.Config.ARGB_8888);
        out.eraseColor(Color.WHITE);
        new Canvas(out).drawBitmap(photo,m,new Paint(Paint.FILTER_BITMAP_FLAG|Paint.ANTI_ALIAS_FLAG));
        return out;
    }

    /** Makes paper white and ink dark, also where a shadow lies on the page:
     *  each spot is compared with the brightest paper around it. */
    private static void clean(Bitmap b) {
        int w = b.getWidth(), h = b.getHeight(), cell = 48, gw = w/cell+2, gh = h/cell+2;
        int[] px = new int[w*h];
        b.getPixels(px,0,w,0,0,w,h);
        float[] paperAt = new float[gw*gh];
        int[] count = new int[256];
        for (int gy=0;gy<gh;gy++) for (int gx=0;gx<gw;gx++) {
            Arrays.fill(count,0);
            int n = 0;
            for (int y=Math.max(0,gy*cell-cell);y<Math.min(h,gy*cell+cell);y+=3)
                for (int x=Math.max(0,gx*cell-cell);x<Math.min(w,gx*cell+cell);x+=3) { count[light(px[y*w+x])]++; n++; }
            int level = 255;
            for (int seen=0;level>0 && (seen += count[level]) <= n/10;) level--;
            paperAt[gy*gw+gx] = Math.max(70,level);
        }
        for (int y=0;y<h;y++) {
            int gy = y/cell; float fy = (float)(y%cell)/cell;
            for (int x=0;x<w;x++) {
                int gx = x/cell; float fx = (float)(x%cell)/cell;
                float top = paperAt[gy*gw+gx]*(1-fx)+paperAt[gy*gw+gx+1]*fx, low = paperAt[(gy+1)*gw+gx]*(1-fx)+paperAt[(gy+1)*gw+gx+1]*fx;
                float paper = top*(1-fy)+low*fy;
                int p = px[y*w+x];
                px[y*w+x] = 0xff000000 | ink((p>>16)&255,paper)<<16 | ink((p>>8)&255,paper)<<8 | ink(p&255,paper);
            }
        }
        b.setPixels(px,0,w,0,0,w,h);
    }
    private static int light(int p) { return (((p>>16)&255)*77+((p>>8)&255)*150+(p&255)*29)>>8; }
    private static int ink(int v, float paper) { return Math.max(0,Math.min(255,(int)((v/paper-.32f)*(255/.6f)))); }

    /** One picture to a page is a small enough part of PDF to write by hand, and
     *  keeps the pictures as JPEG, which Android's own writer doesn't. */
    static void writePdf(OutputStream to, List<byte[]> pictures, List<int[]> sizes) throws IOException {
        List<Long> starts = new ArrayList<>();
        long[] at = {0};
        class Out {
            void raw(byte[] b) throws IOException { to.write(b); at[0] += b.length; }
            void text(String s) throws IOException { raw(s.getBytes(java.nio.charset.StandardCharsets.ISO_8859_1)); }
            void begin() throws IOException { starts.add(at[0]); text(starts.size()+" 0 obj\n"); }
        }
        Out out = new Out();
        out.text("%PDF-1.4\n%\u00e2\u00e3\u00cf\u00d3\n");
        out.begin(); out.text("<</Type/Catalog/Pages 2 0 R>>\nendobj\n");
        StringBuilder kids = new StringBuilder();
        for (int i=0;i<pictures.size();i++) kids.append(3+3*i).append(" 0 R ");
        out.begin(); out.text("<</Type/Pages/Count "+pictures.size()+"/Kids["+kids+"]>>\nendobj\n");
        for (int i=0;i<pictures.size();i++) {
            int w = sizes.get(i)[0], h = sizes.get(i)[1], n = 3+3*i;
            double by = 842.0/Math.max(w,h); // as long as A4
            String pw = String.format(Locale.ROOT,"%.2f",w*by), ph = String.format(Locale.ROOT,"%.2f",h*by);
            out.begin(); out.text("<</Type/Page/Parent 2 0 R/MediaBox[0 0 "+pw+" "+ph+"]/Contents "+(n+1)+" 0 R/Resources<</XObject<</P "+(n+2)+" 0 R>>>>>>\nendobj\n");
            String draw = "q "+pw+" 0 0 "+ph+" 0 0 cm /P Do Q";
            out.begin(); out.text("<</Length "+draw.length()+">>stream\n"+draw+"\nendstream\nendobj\n");
            out.begin(); out.text("<</Type/XObject/Subtype/Image/Width "+w+"/Height "+h+"/ColorSpace/DeviceRGB/BitsPerComponent 8/Filter/DCTDecode/Length "+pictures.get(i).length+">>stream\n");
            out.raw(pictures.get(i)); out.text("\nendstream\nendobj\n");
        }
        long table = at[0];
        out.text("xref\n0 "+(starts.size()+1)+"\n0000000000 65535 f \n");
        for (long s : starts) out.text(String.format(Locale.ROOT,"%010d 00000 n \n",s));
        out.text("trailer<</Size "+(starts.size()+1)+"/Root 1 0 R>>\nstartxref\n"+table+"\n%%EOF\n");
    }
}
