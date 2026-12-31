package io.openclose.remote;

import android.app.DownloadManager;
import android.app.PendingIntent;
import android.content.*;
import android.content.pm.PackageInstaller;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.net.Uri;
import android.os.Build;
import org.json.*;
import java.io.*;
import java.net.*;
import java.security.*;
import javax.net.ssl.HttpsURLConnection;
import static java.nio.charset.StandardCharsets.UTF_8;

// Newer versions of this app, from OpenClose's page on GitHub. It asks once a
// day, unless the user switched that off, and sends nothing about the user.
// Only the user's tap downloads one, and Android asks before it installs it.
final class Update {
    private static final String REPO = "https://github.com/jonathanjasperse/OpenClose/releases";
    private static final String LATEST = "https://api.github.com/repos/jonathanjasperse/OpenClose/releases/latest";
    private static final long DAY = 24*60*60*1000L;

    private static SharedPreferences kept(Context app) { return app.getSharedPreferences("update",0); }

    static String current(Context app) {
        try { return app.getPackageManager().getPackageInfo(app.getPackageName(),0).versionName; }
        catch (PackageManager.NameNotFoundException e) { return ""; }
    }

    /** Whether version a comes after version b. */
    static boolean newer(String a, String b) {
        String plain = "[0-9]{1,5}[.][0-9]{1,5}[.][0-9]{1,5}";
        if (!a.matches(plain) || !b.matches(plain)) return false;
        String[] x = a.split("[.]"), y = b.split("[.]");
        for (int i=0;i<3;i++) {
            int d = Integer.parseInt(x[i]) - Integer.parseInt(y[i]);
            if (d != 0) return d > 0;
        }
        return false;
    }

    private static String name(String version) { return "OpenClose-Android-"+version+".apk"; }

    private static File folder(Context app) throws IOException {
        File dir = app.getExternalFilesDir("updates");
        if (dir == null) throw new Remote.Problem("Android can't reach this phone's storage. Restart the phone and try again.");
        return dir;
    }

    /** What the page shows: this version, a newer one, and how far that is. */
    static synchronized JSONObject state(Context app) throws Exception {
        SharedPreferences p = kept(app);
        String version = p.getString("version",""), current = current(app), state = "";
        long size = p.getLong("size",0), done = 0;
        if (!version.isEmpty() && !newer(version,current)) {
            // It was installed.
            drop(app);
            p.edit().remove("version").apply();
            version = "";
        }
        if (!version.isEmpty()) {
            state = "available";
            long id = p.getLong("download",-1);
            if (id != -1) try (Cursor c = downloads(app).query(new DownloadManager.Query().setFilterById(id))) {
                int status = c != null && c.moveToFirst() ? c.getInt(c.getColumnIndexOrThrow(DownloadManager.COLUMN_STATUS)) : 0;
                if (status == DownloadManager.STATUS_SUCCESSFUL && new File(folder(app),name(version)).length() == size) state = "ready";
                else if (status == DownloadManager.STATUS_RUNNING || status == DownloadManager.STATUS_PENDING || status == DownloadManager.STATUS_PAUSED) {
                    state = "downloading";
                    done = Math.max(0,c.getLong(c.getColumnIndexOrThrow(DownloadManager.COLUMN_BYTES_DOWNLOADED_SO_FAR)));
                } else {
                    drop(app);
                    if (status != 0) state = "failed"; // said once; 0 is one the user canceled in Android
                }
            }
        }
        return new JSONObject().put("on",!p.getBoolean("off",false)).put("current",current).put("version",version).put("size",size)
            .put("done",done).put("state",state).put("page",version.isEmpty() ? REPO : REPO+"/tag/v"+version)
            .put("allowed",app.getPackageManager().canRequestPackageInstalls());
    }

    static void turn(Context app, boolean on) { kept(app).edit().putBoolean("off",!on).apply(); }

    /** Asks GitHub, if it is time to or the user wants to know now. */
    static void look(Context app, boolean asked) throws Exception {
        SharedPreferences p = kept(app);
        long since = System.currentTimeMillis() - p.getLong("asked",0);
        if (!asked && (p.getBoolean("off",false) || since >= 0 && since < DAY)) return;
        JSONObject got;
        HttpsURLConnection c = null;
        try {
            c = (HttpsURLConnection)new URL(LATEST).openConnection();
            c.setConnectTimeout(9000);
            c.setReadTimeout(15000);
            c.setUseCaches(false);
            c.setRequestProperty("User-Agent","OpenClose");
            c.setRequestProperty("Accept","application/vnd.github+json");
            if (c.getResponseCode() != 200) throw new IOException();
            try (InputStream in = c.getInputStream()) { got = new JSONObject(new String(Remote.read(in,4<<20),UTF_8)); }
        } catch (IOException | JSONException e) {
            throw new Remote.Problem("Couldn't ask GitHub for the newest version. Check your internet connection and try again.");
        } finally { if (c != null) c.disconnect(); }
        String version = got.optString("tag_name").replaceFirst("^v","");
        long size = 0;
        String sum = "";
        JSONArray files = got.optJSONArray("assets");
        for (int i=0;files != null && i<files.length();i++) {
            JSONObject f = files.getJSONObject(i);
            if (!f.optString("name").equals(name(version)) || !f.optString("state").equals("uploaded")) continue;
            size = f.optLong("size");
            sum = f.optString("digest").replaceFirst("^sha256:","");
        }
        synchronized (Update.class) {
            p.edit().putLong("asked",System.currentTimeMillis()).apply();
            if (!newer(version,current(app)) || size <= 0 || !sum.matches("[0-9a-f]{64}")) return;
            if (version.equals(p.getString("version","")) && sum.equals(p.getString("sha256",""))) return;
            drop(app); // an older one that was never installed
            p.edit().putString("version",version).putLong("size",size).putString("sha256",sum).apply();
        }
    }

    private static DownloadManager downloads(Context app) { return app.getSystemService(DownloadManager.class); }

    /** Forgets the download, and deletes what there is of it. */
    static synchronized void drop(Context app) {
        SharedPreferences p = kept(app);
        long id = p.getLong("download",-1);
        if (id != -1) downloads(app).remove(id);
        p.edit().remove("download").apply();
        File dir = app.getExternalFilesDir("updates");
        File[] old = dir == null ? null : dir.listFiles();
        if (old != null) for (File f : old) f.delete();
    }

    /** Has Android download it, which goes on while the app is closed. */
    static synchronized void get(Context app) throws Exception {
        String version = kept(app).getString("version","");
        String now = state(app).getString("state");
        if (version.isEmpty() || now.equals("downloading") || now.equals("ready")) return;
        drop(app);
        // The address is put together here, so nothing else can be downloaded.
        DownloadManager.Request r = new DownloadManager.Request(Uri.parse(REPO+"/download/v"+version+"/"+name(version)))
            .setTitle("OpenClose "+version).setDescription("Update")
            .setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE)
            .setDestinationUri(Uri.fromFile(new File(folder(app),name(version))));
        try { kept(app).edit().putLong("download",downloads(app).enqueue(r)).apply(); }
        catch (RuntimeException e) { throw new Remote.Problem("Android's download manager is switched off on this phone. Get the update from OpenClose's page on GitHub instead."); }
    }

    /** Hands the update to Android, which asks the user and installs it. The
     *  checksum is taken from the very bytes that are handed over. */
    static synchronized void install(Context app) throws Exception {
        SharedPreferences p = kept(app);
        String version = p.getString("version","");
        File apk = new File(folder(app),name(version));
        long size = p.getLong("size",0);
        if (version.isEmpty() || apk.length() != size) throw new Remote.Problem("The update isn't there any more. Download it again.");
        PackageInstaller installer = app.getPackageManager().getPackageInstaller();
        for (PackageInstaller.SessionInfo old : installer.getMySessions()) {
            try { installer.abandonSession(old.getSessionId()); } catch (RuntimeException ignored) { /* It just ended. */ }
        }
        PackageInstaller.SessionParams how = new PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL);
        how.setAppPackageName(app.getPackageName());
        how.setSize(size);
        boolean damaged;
        try {
            int id = installer.createSession(how);
            try (PackageInstaller.Session session = installer.openSession(id)) {
                MessageDigest sum = MessageDigest.getInstance("SHA-256");
                try (InputStream in = new DigestInputStream(new FileInputStream(apk),sum); OutputStream out = session.openWrite("app",0,size)) {
                    Remote.copy(in,out);
                    session.fsync(out);
                }
                StringBuilder hex = new StringBuilder();
                for (byte b : sum.digest()) hex.append(String.format("%02x",b));
                damaged = !hex.toString().equals(p.getString("sha256",""));
                if (damaged) session.abandon();
                else {
                    int flags = PendingIntent.FLAG_UPDATE_CURRENT | (Build.VERSION.SDK_INT >= 31 ? PendingIntent.FLAG_MUTABLE : 0);
                    session.commit(PendingIntent.getBroadcast(app,id,new Intent(app,Answer.class),flags).getIntentSender());
                }
            }
        } catch (IOException e) { throw new Remote.Problem("There isn't enough free storage to install the update. Free some and try again."); }
        if (damaged) {
            drop(app);
            throw new Remote.Problem("The update was damaged on its way, so it was deleted. Download it again.");
        }
    }

    /** What Android says about the installation: first that it needs the
     *  user's yes, which it asks for itself, and later if it didn't work. */
    public static final class Answer extends BroadcastReceiver {
        @SuppressWarnings("deprecation")
        @Override public void onReceive(Context context, Intent intent) {
            int status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS,PackageInstaller.STATUS_FAILURE);
            if (status == PackageInstaller.STATUS_PENDING_USER_ACTION) {
                Intent ask = intent.getParcelableExtra(Intent.EXTRA_INTENT);
                if (ask != null) try { context.startActivity(ask.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)); }
                catch (RuntimeException ignored) { /* The app isn't in front. Install can be tapped again. */ }
                return;
            }
            // The user may have said no, which is no failure.
            if (status == PackageInstaller.STATUS_SUCCESS || status == PackageInstaller.STATUS_FAILURE_ABORTED) return;
            java.util.function.BiConsumer<String,Object> page = Drive.notifyUI;
            if (page != null) page.accept("failure",status == PackageInstaller.STATUS_FAILURE_STORAGE
                ? "There isn't enough free storage to install the update. Free some and try again."
                : "Android couldn't install the update. Get it from OpenClose's page on GitHub instead.");
        }
    }
}
