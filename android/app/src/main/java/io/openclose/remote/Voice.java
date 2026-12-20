package io.openclose.remote;

import android.content.res.AssetManager;
import android.media.AudioFormat;
import android.media.AudioRecord;
import android.media.MediaRecorder;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.function.BiConsumer;

// One press owns the recording, transcript and callback. Only a matching
// release may send speech. Cancel, backgrounding and timeouts discard it.
final class Voice {
    static { System.loadLibrary("dictate"); }
    private static native long load(AssetManager assets);
    private static native void free(long handle);
    private static native byte[] decode(long handle, short[] pcm, int length);
    private static final int RATE = 16000;
    private final AssetManager assets;
    private final ExecutorService audio = Executors.newSingleThreadExecutor();
    private long model;
    private Session current;
    private static final class Session {
        volatile boolean finished, cancelled;
    }
    Voice(AssetManager assets) { this.assets = assets; }

    void start(MainActivity owner, BiConsumer<String,String> result) {
        if (current != null) { result.accept("", "Please wait for the last recording."); return; }
        Session s = new Session();
        current = s;
        audio.execute(() -> {
            String text = "", error = "";
            try {
                short[] samples = new short[120*RATE];
                int count = record(s, samples);
                if (!s.cancelled) {
                    if (model == 0) model = load(assets);
                    if (model == 0) throw new IllegalStateException("Couldn't load Whisper. Restart OpenClose.");
                    byte[] bytes = decode(model, samples, count);
                    if (bytes != null) text = clean(new String(bytes, StandardCharsets.UTF_8));
                    if (text.isEmpty()) error = "I couldn't hear any words. Hold and speak again.";
                }
            } catch (IllegalStateException e) { error = e.getMessage(); }
              catch (RuntimeException e) { error = "Couldn't record. Check microphone access and try again."; }
            String words = text, problem = error;
            owner.runOnUiThread(() -> {
                if (current == s) current = null;
                if (s.cancelled) result.accept("", "");
                else result.accept(words, problem);
            });
        });
    }

    static String clean(String words) {
        // Keep names, code, punctuation and deliberate repetitions intact.
        return words.replaceAll("(?i)\\[(?:music|silence|applause|blank_audio)\\]", "")
                .replaceAll("(?i)(^|\\s)(?:um+|uh+|erm+)[,.]?(?=\\s|$)", "$1")
                .replaceAll("\\s+", " ").replaceAll(" +([,.;!?])", "$1").trim();
    }

    private static int record(Session session, short[] samples) {
        int min = AudioRecord.getMinBufferSize(RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT);
        AudioRecord mic = new AudioRecord(MediaRecorder.AudioSource.VOICE_RECOGNITION, RATE,
            AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, Math.max(8192,min));
        int n = 0, audible = 0;
        try {
            if (session.cancelled) return 0;
            mic.startRecording();
            while (!session.finished) {
                if (n == samples.length) throw new IllegalStateException("Stopped at two minutes. Try a shorter prompt.");
                int size = mic.read(samples, n, Math.min(320, samples.length-n));
                if (size <= 0) throw new IllegalStateException("Microphone unavailable. Close other recording apps.");
                for (int i=n; i<n+size; i++) if (Math.abs((int)samples[i]) > 120) audible++;
                n += size;
            }
        } finally {
            mic.release();
        }
        if (n < RATE/4 || audible < 160) throw new IllegalStateException("Hold the microphone while you speak.");
        return n;
    }

    void finish(boolean cancel) {
        if (current == null) return;
        if (cancel) current.cancelled = true;
        current.finished = true;
    }
    void close() {
        finish(true);
        audio.execute(() -> { if (model != 0) free(model); });
        audio.shutdown();
    }
}
