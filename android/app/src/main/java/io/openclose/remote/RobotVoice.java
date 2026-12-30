package io.openclose.remote;

// What the Robot style adds to the lower pitch: a chorus and a little reverb.
// One is made for each reply and hears all of it, so the reverb carries on
// from one sentence into the next. The loudness is never turned up and down
// quickly, because that sounds like talking through a fan.
final class RobotVoice {
    private static final int RATE = Kokoro.rate(true);

    // Chorus: two copies a moment behind the voice, whose delay drifts slowly.
    private final float[] past = new float[1024];
    private int at;
    private double drift;

    // Reverb: four echoes that die away, blurred together by two more delays.
    private final float[][] rooms = {new float[557], new float[643], new float[739], new float[811]};
    private final float[] dull = new float[4];
    private final float[][] blurs = {new float[241], new float[83]};
    private long n;

    private float behind(double ms) {
        double pos = at - ms*RATE/1000 + past.length;
        int i = (int)pos;
        float part = (float)(pos-i);
        return past[i%past.length]*(1-part) + past[(i+1)%past.length]*part;
    }

    void apply(float[] samples) {
        for (int i=0;i<samples.length;i++,n++) {
            float x = samples[i];
            past[at] = x;
            drift += 2*Math.PI/RATE;
            float voice = .80f*x + .20f*behind(15+2.2*Math.sin(.55*drift)) + .20f*behind(23+2.8*Math.sin(.37*drift+2));
            at = (at+1)%past.length;

            float echo = 0;
            for (int r=0;r<rooms.length;r++) {
                float[] room = rooms[r];
                int p = (int)(n%room.length);
                dull[r] += .65f*(room[p]-dull[r]);
                echo += dull[r];
                room[p] = voice + .74f*dull[r];
            }
            for (float[] blur : blurs) {
                int p = (int)(n%blur.length);
                float old = blur[p];
                blur[p] = echo + .5f*old;
                echo = old - .5f*blur[p];
            }
            float y = voice + .07f*echo;
            samples[i] = y/(1+.12f*Math.abs(y)); // no harsh peaks
        }
    }

    // What still rings after the last word.
    float[] tail() {
        float[] rest = new float[RATE/2];
        apply(rest);
        return rest;
    }
}
