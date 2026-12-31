package io.openclose.remote;

import android.content.Context;
import android.content.SharedPreferences;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.Base64;

import java.security.KeyStore;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;

// The pairing must outlast a key store that doesn't answer. Reading it may
// fail then, but never makes a new key, which would lose the pairing for good.
final class PairingCheck {
    private static final String KEY = "OpenClosePhone";

    static void run(Context app) throws Exception {
        SharedPreferences link = app.getSharedPreferences("link",0);
        if (link.contains("desktop")) throw new AssertionError("This phone is paired. Use an empty one.");
        KeyStore keys = KeyStore.getInstance("AndroidKeyStore");
        keys.load(null);
        try {
            KeyGenerator g = KeyGenerator.getInstance("AES","AndroidKeyStore");
            g.init(new KeyGenParameterSpec.Builder(KEY,KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());
            Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
            c.init(Cipher.ENCRYPT_MODE,g.generateKey());
            byte[] text = c.doFinal("{\"host\":\"100.64.0.1\",\"pin\":\"made up\",\"token\":\"made up\"}".getBytes("UTF-8"));
            byte[] blob = new byte[12+text.length];
            System.arraycopy(c.getIV(),0,blob,0,12);
            System.arraycopy(text,0,blob,12,text.length);
            String kept = Base64.encodeToString(blob,Base64.NO_WRAP);
            link.edit().putString("desktop",kept).commit();
            if (!Remote.restore(app).address().equals("100.64.0.1")) throw new AssertionError("The pairing wasn't read");

            keys.deleteEntry(KEY);
            boolean failed = false;
            try { Remote.restore(app); } catch (Exception e) { failed = true; }
            if (!failed || keys.containsAlias(KEY)) throw new AssertionError("Reading the pairing made a new key");
            if (!kept.equals(link.getString("desktop",""))) throw new AssertionError("The pairing was changed");
        } finally {
            keys.deleteEntry(KEY);
            link.edit().clear().commit();
        }
    }
}
