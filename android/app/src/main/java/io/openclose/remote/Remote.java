package io.openclose.remote;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.Base64;
import org.json.JSONObject;
import java.io.*;
import java.net.*;
import java.security.KeyStore;
import java.security.KeyStoreException;
import java.security.MessageDigest;
import java.security.cert.CertificateException;
import java.security.cert.X509Certificate;
import javax.crypto.*;
import javax.crypto.spec.GCMParameterSpec;
import javax.net.ssl.*;
import static java.nio.charset.StandardCharsets.UTF_8;

// The WebView never has the bearer token, nor a general purpose network API.
final class Remote {
    private final String host, pin;
    private final SSLSocketFactory sockets;
    private String token;
    private static final String ALIAS = "OpenClosePhone";
    static final class Problem extends IOException {
        Problem(String detail) { super(detail); }
    }

    private Remote(String host, String pin, String token) throws Exception {
        if (!host.matches("100\\.([6-9][0-9]|1[0-2][0-9])\\.[0-9]{1,3}\\.[0-9]{1,3}") ||
            !android.net.InetAddresses.isNumericAddress(host) ||
            Integer.parseInt(host.split("\\.")[1]) < 64 || Integer.parseInt(host.split("\\.")[1]) > 127)
            throw new Problem("Enter the Tailscale IPv4 address shown in desktop Settings.");
        this.host = host;
        this.pin = pin;
        this.token = token;
        SSLContext tls = SSLContext.getInstance("TLS");
        tls.init(null, new TrustManager[]{new X509TrustManager() {
            public X509Certificate[] getAcceptedIssuers() { return new X509Certificate[0]; }
            public void checkClientTrusted(X509Certificate[] chain, String auth) throws CertificateException {
                throw new CertificateException();
            }
            public void checkServerTrusted(X509Certificate[] chain, String auth) throws CertificateException {
                if (chain.length != 1) throw new CertificateException();
                chain[0].checkValidity();
                try {
                    byte[] digest = MessageDigest.getInstance("SHA-256").digest(chain[0].getEncoded());
                    StringBuilder hex = new StringBuilder();
                    for (int i = 0; i < 12; ++i) hex.append(String.format("%02x", digest[i]));
                    if (!pin.equals(hex.toString())) throw new CertificateException("Wrong desktop.");
                } catch (java.security.NoSuchAlgorithmException e) { throw new CertificateException(e); }
            }
        }}, null);
        sockets = tls.getSocketFactory();
    }

    String address() { return host; }

    /** The key the pairing is locked with. Android says there is none when its
     *  key store fails to answer, too, and a new one would replace it and make
     *  the pairing unreadable for good. So only pairing may make one. */
    private static SecretKey key(boolean pairing) throws Exception {
        KeyStore keys = KeyStore.getInstance("AndroidKeyStore");
        keys.load(null);
        SecretKey kept = (SecretKey) keys.getKey(ALIAS, null);
        if (kept != null) return kept;
        if (!pairing) throw new KeyStoreException();
        KeyGenerator g = KeyGenerator.getInstance("AES", "AndroidKeyStore");
        g.init(new KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());
        return g.generateKey();
    }

    static Remote restore(Context context) throws Exception {
        String value = context.getSharedPreferences("link", 0).getString("desktop", null);
        if (value == null) return null;
        byte[] blob = Base64.decode(value, Base64.NO_WRAP);
        Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
        c.init(Cipher.DECRYPT_MODE, key(false), new GCMParameterSpec(128, blob, 0, 12));
        JSONObject info = new JSONObject(new String(c.doFinal(blob, 12, blob.length-12), UTF_8));
        return new Remote(info.getString("host"), info.getString("pin"), info.getString("token"));
    }

    static Remote pair(Context context, String ip, String code) throws Exception {
        code = code.replaceAll("[-\\s]", "").toLowerCase(java.util.Locale.ROOT);
        if (!code.matches("[0-9a-f]{24}[0-9]{8}")) throw new Problem("Enter all eight groups of the pairing code.");
        Remote r = new Remote(ip.trim(), code.substring(0,24), "");
        HttpsURLConnection conn = r.connect("/pair");
        conn.setRequestMethod("POST");
        conn.setRequestProperty("X-Pair-Code", code.substring(24));
        r.token = new JSONObject(response(conn)).getString("token");
        JSONObject info = new JSONObject().put("host", r.host).put("pin", r.pin).put("token", r.token);
        Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
        c.init(Cipher.ENCRYPT_MODE, key(true));
        ByteArrayOutputStream blob = new ByteArrayOutputStream();
        blob.write(c.getIV());
        blob.write(c.doFinal(info.toString().getBytes(UTF_8)));
        if (!context.getSharedPreferences("link", 0).edit().putString("desktop",
            Base64.encodeToString(blob.toByteArray(), Base64.NO_WRAP)).commit())
            throw new Problem("Couldn't save this computer. Free some phone storage and pair again.");
        return r;
    }

    HttpsURLConnection connect(String path) throws IOException {
        HttpsURLConnection c = (HttpsURLConnection)new URL("https://" + host + ":43871" + path).openConnection(Proxy.NO_PROXY);
        c.setSSLSocketFactory(sockets);
        c.setInstanceFollowRedirects(false);
        c.setConnectTimeout(9000);
        c.setReadTimeout(45000);
        c.setUseCaches(false);
        if (!token.isEmpty()) c.setRequestProperty("Authorization", "Bearer " + token);
        return c;
    }

    static InputStream checked(HttpsURLConnection c) throws IOException {
        int status = c.getResponseCode();
        if (status == 200) return c.getInputStream();
        try (InputStream input = c.getErrorStream()) {
            if (input != null) throw new Problem(new String(read(input, 4096), UTF_8).trim());
        }
        throw new Problem("The computer refused this request. Check desktop Settings.");
    }

    static byte[] read(InputStream input, int max) throws IOException {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        byte[] chunk = new byte[16384];
        for (int n; (n = input.read(chunk)) != -1;) {
            if (out.size() + n > max) throw new Problem("This reply is too large to open on your phone.");
            out.write(chunk, 0, n);
        }
        return out.toByteArray();
    }

    static String response(HttpsURLConnection c) throws IOException {
        try (InputStream in = checked(c)) { return new String(read(in, 48<<20), UTF_8); }
        finally { c.disconnect(); }
    }

    String request(String route, String json) throws IOException {
        if (!route.matches("state|screens|control|chat|effort|search|ahead|model|plan|context|skills|skill|contacts|contact|goal|delete|send|queue|stop|resolve|browse|link|newproject|tree|read|findin|version|create|savefile|history|undo|run|output|endrun|pages|drive/[a-z]{3,9}"))
            throw new Problem("This version of the phone app can't do that. Update OpenClose on this phone.");
        HttpsURLConnection c = connect("/" + route);
        byte[] data = json.getBytes(UTF_8);
        c.setDoOutput(true);
        c.setRequestProperty("Content-Type", "application/json");
        c.setFixedLengthStreamingMode(data.length);
        try (OutputStream out = c.getOutputStream()) { out.write(data); }
        return response(c);
    }

    String upload(String name, InputStream input) throws IOException {
        HttpsURLConnection c = connect("/upload?name=" + URLEncoder.encode(name, "UTF-8"));
        c.setDoOutput(true);
        c.setChunkedStreamingMode(64 * 1024);
        try (OutputStream out = c.getOutputStream()) { copy(input, out); }
        return response(c);
    }

    /** The next picture of a display, or why there isn't one. */
    HttpsURLConnection screen(String path) throws IOException {
        if (!path.matches(SCREEN)) throw new IOException();
        return connect("/" + path);
    }
    static final String SCREEN = "screen/[0-9]{1,2}[?]w=[0-9]{3,4}&after=[0-9]{1,20}";

    /** A connection to a page of a project, for ProjectPage. */
    Socket page(String id) throws IOException {
        Socket plain = new Socket(Proxy.NO_PROXY);
        try {
            plain.connect(new InetSocketAddress(host,43871),9000);
            plain.setTcpNoDelay(true);
            plain.setSoTimeout(15000);
            SSLSocket s = (SSLSocket)sockets.createSocket(plain,host,43871,true);
            s.startHandshake(); // checks the pin
            s.getOutputStream().write(("GET /page/" + id + " HTTP/1.1\r\nHost: " + host + "\r\nAuthorization: Bearer " + token +
                "\r\nConnection: Upgrade\r\nUpgrade: openclose-page\r\n\r\n").getBytes(UTF_8));
            String head = new String(ProjectPage.head(s.getInputStream(),8192),UTF_8);
            if (!head.startsWith("HTTP/1.1 101 ")) {
                java.util.regex.Matcher size = java.util.regex.Pattern.compile("(?i)\r\ncontent-length: *([0-9]{1,4})\r\n").matcher(head);
                byte[] why = new byte[size.find() ? Integer.parseInt(size.group(1)) : 0];
                new DataInputStream(s.getInputStream()).readFully(why);
                throw new Problem(new String(why,UTF_8).trim());
            }
            s.setSoTimeout(0);
            return s;
        } catch (IOException e) { plain.close(); throw e; }
    }

    static String problem(HttpsURLConnection c) throws IOException {
        try { checked(c).close(); return ""; }
        catch (Problem p) { return p.getMessage(); }
    }

    InputStream file(String id) throws IOException {
        if (!id.matches("[0-9a-f]{18}")) throw new IOException();
        return checked(connect("/file/" + id));
    }

    static void copy(InputStream input, OutputStream out) throws IOException {
        byte[] chunk = new byte[65536];
        for (int n; (n = input.read(chunk)) != -1;) out.write(chunk, 0, n);
    }
}
