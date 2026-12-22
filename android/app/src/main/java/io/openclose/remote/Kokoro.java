package io.openclose.remote;

import android.content.res.AssetFileDescriptor;
import android.content.res.AssetManager;

import ai.onnxruntime.OnnxTensor;
import ai.onnxruntime.OrtEnvironment;
import ai.onnxruntime.OrtException;
import ai.onnxruntime.OrtSession;

import java.io.FileInputStream;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.nio.FloatBuffer;
import java.nio.LongBuffer;
import java.nio.channels.FileChannel;
import java.text.Normalizer;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

// Owned by one synthesis thread. All three files are mapped directly from the
// signed APK. Voice slots are in the order written by prepare-reader.py.
final class Kokoro implements AutoCloseable {
    static final int RATE = 24000;
    static final String[] NAMES = {"George", "Fable", "Daniel", "Lewis"};
    private static final Pattern PART = Pattern.compile("[a-zA-Z]+(?:'[a-zA-Z]+)?|[0-9]+|[;:,.!?]");
    private static final Pattern INITIALS = Pattern.compile("AI|API|USB|GPU|CPU|UK|US|URL|UI|PC|APK|HTML|CSS|SQL|TTS|GB|MB|PDF");
    private static final String PUNCT = ";:,.!?";
    private final OrtEnvironment env = OrtEnvironment.getEnvironment();
    private final OrtSession session;
    private final ByteBuffer dictionary, voices;
    private static final String[] SMALL = ("zero one two three four five six seven eight nine ten eleven twelve thirteen " +
            "fourteen fifteen sixteen seventeen eighteen nineteen").split(" ");
    private static final String[] TENS = "zero ten twenty thirty forty fifty sixty seventy eighty ninety".split(" ");

    private static String spell(int n) {
        if (n < 20) return SMALL[n];
        int scale = n>=1000000 ? 1000000 : n>=1000 ? 1000 : n>=100 ? 100 : 10;
        String prefix = scale==10 ? TENS[n/10] : spell(n/scale) +
                (scale==100 ? " hundred" : scale==1000 ? " thousand" : " million");
        int rest = n%scale;
        return rest==0 ? prefix : prefix+(scale>=100 && rest<100 ? " and " : " ")+spell(rest);
    }

    private static ByteBuffer map(AssetManager assets, String file) throws IOException {
        try (AssetFileDescriptor fd = assets.openFd("reader/" + file);
             FileInputStream stream = fd.createInputStream()) {
            return stream.getChannel().map(FileChannel.MapMode.READ_ONLY,
                    fd.getStartOffset(), fd.getLength()).order(ByteOrder.LITTLE_ENDIAN);
        }
    }

    Kokoro(AssetManager assets) throws IOException, OrtException {
        dictionary = map(assets, "dictionary.bin");
        voices = map(assets, "british.bin");
        try (OrtSession.SessionOptions options = new OrtSession.SessionOptions()) {
            options.setIntraOpNumThreads(Math.min(4, Runtime.getRuntime().availableProcessors()));
            options.setInterOpNumThreads(1);
            options.setOptimizationLevel(OrtSession.SessionOptions.OptLevel.ALL_OPT);
            options.addConfigEntry("session.intra_op.allow_spinning", "0");
            session = env.createSession(map(assets, "kokoro.onnx"), options);
        }
    }

    @Override public void close() throws OrtException { session.close(); }

    private boolean lookup(String key, StringBuilder out) {
        int count = dictionary.getInt(0);
        int lo = 0, hi = count;
        while (lo < hi) {
            int mid = (lo + hi) >>> 1;
            int pos = 4 + count * 4 + dictionary.getInt(4 + mid * 4);
            int i = 0;
            while (i < key.length() && key.charAt(i) == dictionary.get(pos + i)) i++;
            int diff = (i == key.length() ? 0 : key.charAt(i)) - dictionary.get(pos + i);
            if (diff < 0) hi = mid;
            else if (diff > 0) lo = mid + 1;
            else {
                for (int j = pos + i + 1; dictionary.get(j) != 0; j++)
                    out.append((char)(dictionary.get(j) & 255));
                return true;
            }
        }
        return false;
    }

    private void word(String raw, StringBuilder out) {
        String key = raw.toLowerCase(Locale.ROOT);
        if (!INITIALS.matcher(raw).matches()
                && lookup(key, out)) return;
        if (key.endsWith("'s") && lookup(key.substring(0, key.length()-2), out)) {
            out.append((char) 68); // z
            return;
        }
        // Spell unfamiliar identifiers instead of silently losing a word.
        for (int i = 0; i < key.length(); ++i) {
            if (key.charAt(i) == '\'') continue;
            if (i > 0) out.append((char)16);
            lookup(key.substring(i,i+1),out);
        }
    }

    private void number(String digits, StringBuilder out) {
        if (digits.length() > 9 || digits.startsWith("0")) {
            for (int i = 0; i < digits.length(); i++) {
                if (i > 0) out.append((char)16);
                word(SMALL[digits.charAt(i)-'0'], out);
            }
        } else {
            for (String w : spell(Integer.parseInt(digits)).split(" ")) {
                if (out.length() > 0) out.append((char)16);
                word(w, out);
            }
        }
    }

    // Each character holds a single token ID. Bound input by phonemes, not
    // characters, since a number or an abbreviation may expand substantially.
    List<long[]> chunks(String text) {
        String normalized = Normalizer.normalize(text, Normalizer.Form.NFD).replaceAll("\\p{M}+", "")
                .replace('’','\'').replace("&"," and ").replace("%"," percent ")
                .replaceAll("(?<=\\d),(?=\\d{3}\\b)", "")
                .replaceAll("(?<=\\d)\\.(?=\\d)", " point ");
        Matcher m = PART.matcher(normalized);
        List<long[]> result = new ArrayList<>();
        StringBuilder sentence = new StringBuilder(), piece = new StringBuilder();
        while (m.find()) {
            String raw = m.group();
            int punct = PUNCT.indexOf(raw.charAt(0));
            if (punct >= 0) {
                if (sentence.length() == 0 || sentence.charAt(sentence.length()-1) <= 6) continue;
                sentence.append((char)(punct+1));
                if (punct >= 3 || sentence.length() >= (result.isEmpty() ? 32 : 96)) finish(result,sentence);
                continue;
            }
            piece.setLength(0);
            if (Character.isDigit(raw.charAt(0))) number(raw,piece);
            else word(raw,piece);
            int limit = result.isEmpty() ? 68 : 156;
            if (sentence.length() > 0 && sentence.length()+piece.length() > limit) finish(result,sentence);
            if (sentence.length() > 0) sentence.append((char)16);
            for (int i=0;i<piece.length();i++) {
                if (sentence.length() >= 180) finish(result,sentence);
                sentence.append(piece.charAt(i));
            }
        }
        finish(result,sentence);
        return result;
    }

    private static void finish(List<long[]> result, StringBuilder sentence) {
        int len = sentence.length();
        if (len == 0) return;
        if (sentence.charAt(len-1)>6) sentence.append((char)3);
        long[] tokens = new long[sentence.length()+2]; // leading and trailing PAD
        for (int i=0;i<sentence.length();i++) tokens[i+1]=sentence.charAt(i);
        result.add(tokens);
        sentence.setLength(0);
    }

    float[] render(long[] tokens, int voice, float speed, OrtSession.RunOptions run) throws OrtException {
        int offset = (voice*510 + tokens.length-2)*256*4;
        ByteBuffer style = voices.duplicate().order(ByteOrder.LITTLE_ENDIAN);
        style.position(offset);
        style.limit(offset+256*4);
        try (OnnxTensor ids = OnnxTensor.createTensor(env, LongBuffer.wrap(tokens), new long[]{1,tokens.length});
             OnnxTensor speaker = OnnxTensor.createTensor(env, style.asFloatBuffer(), new long[]{1,256});
             OnnxTensor pace = OnnxTensor.createTensor(env, FloatBuffer.wrap(new float[]{speed}), new long[]{1})) {
            Map<String,OnnxTensor> inputs = new HashMap<>();
            inputs.put("tokens",ids);
            inputs.put("style",speaker);
            inputs.put("speed",pace);
            try (OrtSession.Result audio = session.run(inputs,run)) {
                return (float[]) audio.get(0).getValue();
            }
        }
    }

    static int rate(boolean robot) { return robot ? 21382 : RATE; } // two semitones down

    // Keep the dry speech dominant for consonants. Ring modulation and a
    // short metallic reflection add the robot texture. No per-sample trig.
    static void filter(float[] samples, boolean robot) {
        if (!robot) return;
        float[] delay = new float[127];
        double phase = 0, step = 2*Math.PI*43/rate(true);
        double sin = Math.sin(step), cos = Math.cos(step), carrier = 1;
        float low = 0;
        for (int i=0;i<samples.length;i++) {
            float x = samples[i];
            low += 0.21f*(x-low);
            float wet = (float)((x*.74f+low*.26f)*(.88+.30*carrier)) + .17f*delay[i%delay.length];
            delay[i%delay.length]=x;
            samples[i] = wet * 1.12f / (1 + .32f*Math.abs(wet));
            double next = carrier*cos-phase*sin;
            phase = phase*cos+carrier*sin;
            carrier = next;
        }
    }
}
