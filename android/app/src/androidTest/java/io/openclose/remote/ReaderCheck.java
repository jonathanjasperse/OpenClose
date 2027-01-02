package io.openclose.remote;

import android.app.Instrumentation;
import android.os.Bundle;
import android.os.SystemClock;

import java.io.FileOutputStream;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import ai.onnxruntime.OrtSession;

// Instrumentation runs on the target ABI and uses the actual packaged assets.
// Only this test saves a sample, in the debug app's private directory.
public final class ReaderCheck extends Instrumentation {
    @Override public void onCreate(Bundle args) { super.onCreate(args); start(); }

    // How much the loudness of a steady tone jumps within a hundredth of a
    // second. The chorus may drift slowly, but a voice that flutters sounds as
    // if it went through a fan.
    private static double flutter() {
        double worst=0;
        for (int hz : new int[]{110,180,300}) {
            float[] tone=new float[Kokoro.rate(true)];
            for (int i=0;i<tone.length;i++) tone[i]=(float)(.3*Math.sin(2*Math.PI*hz*i/tone.length));
            new RobotVoice().apply(tone);
            int window=tone.length/hz, step=tone.length/100;
            for (int at=tone.length/2;at+step+window<tone.length;at+=window) {
                double one=0, two=0;
                for (int i=at;i<at+window;i++) { one+=tone[i]*tone[i]; two+=tone[i+step]*tone[i+step]; }
                worst=Math.max(worst,Math.abs(Math.sqrt(one/two)-1));
            }
        }
        return worst;
    }

    // Playing has to come to an end by itself, also when the reply is one word.
    private long play(String text, boolean robot) throws Exception {
        java.util.concurrent.CompletableFuture<String> end=new java.util.concurrent.CompletableFuture<>();
        long began=SystemClock.elapsedRealtime();
        new SpeechPlayer(getTargetContext().getAssets(),text,0,robot,1,new SpeechPlayer.Listener() {
            public void playing() {}
            public void finished(String error) { end.complete(error); }
        });
        String error=end.get(30,java.util.concurrent.TimeUnit.SECONDS);
        if (!error.isEmpty()) throw new AssertionError(error);
        return SystemClock.elapsedRealtime()-began;
    }

    @Override public void onStart() {
        Bundle results = new Bundle();
        long start = SystemClock.elapsedRealtime();
        try (Kokoro engine = new Kokoro(getTargetContext().getAssets());
             OrtSession.RunOptions options = new OrtSession.RunOptions()) {
            PairingCheck.run(getTargetContext());
            PageCheck.run(this);
            results.putLong("loadMs",SystemClock.elapsedRealtime()-start);
            String phrase = "Your project is ready. You can see the code in our conversation history.";
            for (long[] ids : engine.chunks("OpenClose has 27 files. " + "12345 ".repeat(80))) {
                if (ids.length<3 || ids.length>184 || ids[0]!=0 || ids[ids.length-1]!=0)
                    throw new AssertionError("Bad token count");
            }
            double flutter=flutter();
            results.putDouble("flutter",flutter);
            if (flutter>.1) throw new AssertionError("The robot voice flutters: "+flutter);
            for (int voice=0;voice<4;voice++) {
                boolean robot = voice==0;
                long began = SystemClock.elapsedRealtime();
                RobotVoice effect=new RobotVoice();
                int count=0;
                double energy=0;
                try (FileOutputStream file=getTargetContext().openFileOutput("voice"+voice+".pcm",0)) {
                    for (long[] ids : engine.chunks(phrase)) {
                        float[] samples=engine.render(ids,voice,(float)Kokoro.RATE/Kokoro.rate(robot),options);
                        if (robot) {
                            try (FileOutputStream dry=getTargetContext().openFileOutput("dry.pcm",count==0?0:android.content.Context.MODE_APPEND)) {
                                ByteBuffer pcm=ByteBuffer.allocate(4*samples.length).order(ByteOrder.LITTLE_ENDIAN);
                                for (float s:samples) pcm.putFloat(s);
                                dry.write(pcm.array());
                            }
                            effect.apply(samples);
                        }
                        if (count==0) results.putLong("firstMs"+voice,SystemClock.elapsedRealtime()-began);
                        ByteBuffer pcm=ByteBuffer.allocate(2*samples.length).order(ByteOrder.LITTLE_ENDIAN);
                        for (float sample:samples) {
                            energy+=sample*sample;
                            pcm.putShort((short)(32767*Math.max(-1,Math.min(1,sample))));
                        }
                        file.write(pcm.array());
                        count+=samples.length;
                    }
                }
                if (count<10000 || !Double.isFinite(energy) || energy/count<0.00001)
                    throw new AssertionError("Invalid audio");
                results.putLong("audioMs"+voice,1000L*count/Kokoro.rate(robot));
                results.putLong("renderMs"+voice,SystemClock.elapsedRealtime()-began);
            }
            results.putLong("playWordMs",play("Yes.",false));
            results.putLong("playWordRobotMs",play("Yes.",true));
            results.putLong("playMs",play(phrase,true));
            finish(-1,results);
        } catch(Throwable t) {
            results.putString("error",android.util.Log.getStackTraceString(t));
            finish(0,results);
        }
    }
}
