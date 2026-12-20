#include <android/asset_manager_jni.h>
#include <jni.h>
#include <string>
#include <vector>
#include "whisper.h"

// All calls run on one audio worker. Keep the model warm between prompts.
extern "C" JNIEXPORT jlong JNICALL
Java_io_openclose_remote_Voice_load(JNIEnv *env, jclass, jobject manager) {
    AAsset *asset = AAssetManager_open(AAssetManager_fromJava(env, manager),
                                      "speech.bin", AASSET_MODE_BUFFER);
    if (!asset) return 0;
    auto params = whisper_context_default_params();
    params.use_gpu = false;
    auto data = const_cast<void *>(AAsset_getBuffer(asset));
    auto ctx = data ? whisper_init_from_buffer_with_params(data, AAsset_getLength(asset), params) : nullptr;
    AAsset_close(asset);
    return reinterpret_cast<jlong>(ctx);
}

extern "C" JNIEXPORT void JNICALL
Java_io_openclose_remote_Voice_free(JNIEnv *, jclass, jlong handle) {
    whisper_free(reinterpret_cast<whisper_context *>(handle));
}

extern "C" JNIEXPORT jbyteArray JNICALL
Java_io_openclose_remote_Voice_decode(JNIEnv *env, jclass, jlong handle, jshortArray pcm, jint n) {
    if (!handle || n <= 0 || n > env->GetArrayLength(pcm)) return nullptr;
    auto ctx = reinterpret_cast<whisper_context *>(handle);
    std::vector<float> samples(n);
    auto raw = env->GetShortArrayElements(pcm, nullptr);
    if (!raw) return nullptr;
    for (int i = 0; i < n; ++i) samples[i] = raw[i] / 32768.f;
    env->ReleaseShortArrayElements(pcm, raw, JNI_ABORT);
    auto p = whisper_full_default_params(WHISPER_SAMPLING_GREEDY);
    p.language = "en";
    p.n_threads = 4;
    p.no_context = true;
    p.print_progress = p.print_realtime = p.print_timestamps = p.print_special = false;
    p.suppress_nst = true;
    p.greedy.best_of = 1;
    p.temperature_inc = 0;
    if (whisper_full(ctx, p, samples.data(), n) != 0) return nullptr;
    std::string text;
    for (int i = 0; i < whisper_full_n_segments(ctx); ++i) {
        if (whisper_full_get_segment_no_speech_prob(ctx, i) < 0.7f)
            text += whisper_full_get_segment_text(ctx, i);
    }
    // JNI strings use modified UTF-8. Return ordinary UTF-8 without conversion.
    auto out = env->NewByteArray(text.size());
    if (out) env->SetByteArrayRegion(out, 0, text.size(), reinterpret_cast<const jbyte *>(text.data()));
    return out;
}
