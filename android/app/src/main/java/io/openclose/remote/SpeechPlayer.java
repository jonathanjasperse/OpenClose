package io.openclose.remote;

import android.content.res.AssetManager;
import android.media.AudioAttributes;
import android.media.AudioFormat;
import android.media.AudioTrack;
import android.os.Handler;
import android.os.Looper;

import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.Executors;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.TimeUnit;
import ai.onnxruntime.OrtSession;

final class SpeechPlayer {
    interface Listener {
        void playing();
        void finished(String error);
    }

    static final AudioAttributes ATTRIBUTES = new AudioAttributes.Builder()
        .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).setUsage(AudioAttributes.USAGE_MEDIA).build();

    // Serialise inference, including model allocation and release. The output
    // thread consumes PCM while the next sentence runs on the CPU.
    private static final ScheduledExecutorService worker = Executors.newSingleThreadScheduledExecutor();
    private static Kokoro engine;
    private static ScheduledFuture<?> expiry;
    private static final float[] END = new float[0];

    static void warm(AssetManager assets) {
        worker.execute(() -> {
            try {
                if (engine == null) engine = new Kokoro(assets);
                expireLater();
            } catch (Exception | LinkageError ignored) { /* Retry when asked to read. */ }
        });
    }

    private static void expireLater() {
        if (expiry != null) expiry.cancel(false);
        expiry = worker.schedule(() -> {
            try { if (engine!=null) engine.close(); } catch (Exception ignored) {}
            engine=null;
        }, 2, TimeUnit.MINUTES);
    }

    private final ArrayBlockingQueue<float[]> audio = new ArrayBlockingQueue<>(2);
    private final Handler main = new Handler(Looper.getMainLooper());
    private final Listener listener;
    private final AudioTrack track;
    private final Thread output;
    private final int room; // samples the track holds
    private volatile boolean cancelled, paused;
    private OrtSession.RunOptions run;
    private volatile String error = "";

    SpeechPlayer(AssetManager assets, String text, int voice, boolean robot, float speed, Listener listener) {
        this.listener = listener;
        int rate = Kokoro.rate(robot);
        int min = AudioTrack.getMinBufferSize(rate, AudioFormat.CHANNEL_OUT_MONO, AudioFormat.ENCODING_PCM_FLOAT);
        track = new AudioTrack.Builder().setAudioAttributes(ATTRIBUTES)
            .setAudioFormat(new AudioFormat.Builder().setEncoding(AudioFormat.ENCODING_PCM_FLOAT)
                .setChannelMask(AudioFormat.CHANNEL_OUT_MONO).setSampleRate(rate).build())
            // Half a second, so that making the next sentence can't starve it.
            .setBufferSizeInBytes(Math.max(min*2, rate/2*4)).setTransferMode(AudioTrack.MODE_STREAM).build();
        room = track.getBufferSizeInFrames();
        output = new Thread(this::play, "OpenClose speech");
        output.start();
        worker.execute(() -> {
            if (cancelled) return;
            try {
                if (engine == null) engine = new Kokoro(assets);
                try (OrtSession.RunOptions options = new OrtSession.RunOptions()) {
                    synchronized (this) { run=options; }
                    try {
                        RobotVoice effect = robot ? new RobotVoice() : null;
                        boolean spoke = false;
                        for (long[] ids : engine.chunks(text)) {
                            if (cancelled) return;
                            float[] samples = engine.render(ids, voice, speed*Kokoro.RATE/rate, options);
                            if (samples.length==0) continue;
                            if (effect!=null) effect.apply(samples);
                            offer(samples);
                            spoke = true;
                        }
                        if (effect!=null && spoke) offer(effect.tail());
                    } finally { synchronized (this) { run=null; } }
                }
            } catch (Exception | LinkageError ex) {
                if (!cancelled) error = "Couldn't read this reply. Try again or select another voice.";
            } finally {
                expireLater();
                try { offer(END); } catch (InterruptedException ex) { Thread.currentThread().interrupt(); }
            }
        });
    }

    private void offer(float[] pcm) throws InterruptedException {
        while (!cancelled && !audio.offer(pcm,100,TimeUnit.MILLISECONDS)) { /* bounded look-ahead */ }
    }

    private void play() {
        android.os.Process.setThreadPriority(android.os.Process.THREAD_PRIORITY_AUDIO);
        long written=0;
        try {
            while (!cancelled) {
                float[] samples = audio.take();
                if (samples == END) break;
                if (written==0) {
                    synchronized (this) {
                        if (cancelled) return;
                        if (!paused) track.play();
                    }
                    main.post(() -> { if (!cancelled) listener.playing(); });
                }
                for (int pos=0;pos<samples.length && !cancelled;) {
                    if (paused) { Thread.sleep(30); continue; }
                    int n=track.write(samples,pos,Math.min(2048,samples.length-pos),AudioTrack.WRITE_BLOCKING);
                    if (n<0) throw new IllegalStateException();
                    pos+=n;
                    written+=n;
                }
            }
            if (written==0 && error.isEmpty()) error="There isn't any English text to read here.";
            // Playback only begins once the buffer is full, so a very short
            // reply is followed by silence.
            for (long filled=written; written>0 && filled<room && !cancelled;) {
                if (paused) { Thread.sleep(30); continue; }
                int n=track.write(new float[2048],0,(int)Math.min(2048,room-filled),AudioTrack.WRITE_BLOCKING);
                if (n<0) throw new IllegalStateException();
                filled+=n;
            }
            while (!cancelled && Integer.toUnsignedLong(track.getPlaybackHeadPosition())<written) Thread.sleep(25);
        } catch (InterruptedException ignored) {
        } catch (RuntimeException ex) {
            error="Audio playback stopped. Check your sound output and try again.";
        } finally {
            main.post(() -> {
                if (!cancelled) listener.finished(error);
                track.release();
            });
        }
    }

    synchronized void pause(boolean value) {
        if (cancelled) return;
        paused=value;
        if (paused) track.pause(); else track.play();
    }

    synchronized void stop() {
        cancelled=true;
        track.pause();
        track.flush();
        output.interrupt();
        if (run!=null) {
            try { run.setTerminate(true); } catch (Exception ignored) { /* Discard late output. */ }
        }
    }
}
