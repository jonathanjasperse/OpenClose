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

    @Override public void onStart() {
        Bundle results = new Bundle();
        long start = SystemClock.elapsedRealtime();
        try (Kokoro engine = new Kokoro(getTargetContext().getAssets());
             OrtSession.RunOptions options = new OrtSession.RunOptions()) {
            results.putLong("loadMs",SystemClock.elapsedRealtime()-start);
            String phrase = "Your project is ready. You can see the code in our conversation history.";
            for (long[] ids : engine.chunks("OpenClose has 27 files. " + "12345 ".repeat(80))) {
                if (ids.length<3 || ids.length>184 || ids[0]!=0 || ids[ids.length-1]!=0)
                    throw new AssertionError("Bad token count");
            }
            for (int voice=0;voice<4;voice++) {
                boolean robot = voice==0;
                long began = SystemClock.elapsedRealtime();
                int count=0;
                double energy=0;
                try (FileOutputStream file=getTargetContext().openFileOutput("voice"+voice+".pcm",0)) {
                    for (long[] ids : engine.chunks(phrase)) {
                        float[] samples=engine.render(ids,voice,(float)Kokoro.RATE/Kokoro.rate(robot),options);
                        Kokoro.filter(samples,robot);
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
            finish(-1,results);
        } catch(Throwable t) {
            results.putString("error",android.util.Log.getStackTraceString(t));
            finish(0,results);
        }
    }
}
