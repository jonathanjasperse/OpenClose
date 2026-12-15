// The browser only captures audio. Speech recognition runs in the bundled
// desktop helper, independently of the selected chat model.
export const maxSeconds = 120;
const sampleRate = 16000;

export function insertTranscript(draft: string, start: number, end: number, transcript: string) {
  const left = draft.slice(0, start);
  const right = draft.slice(end);
  const text = transcript.trim();
  const before = left && !/[\s([{]$/.test(left) && !/^[,.!?;:]/.test(text) ? " " : "";
  const after = right && !/^[\s,.!?;:)\]}]/.test(right) ? " " : "";
  const prefix = left + before + text;
  return { draft: prefix + after + right, caret: prefix.length };
}

export function encodeSamples(samples: Float32Array) {
  const bytes = new Uint8Array(samples.length * 2);
  const view = new DataView(bytes.buffer);
  for (let i = 0; i < samples.length; i++) {
    const value = Math.max(-1, Math.min(1, samples[i]));
    view.setInt16(i * 2, Math.round(value * (value < 0 ? 32768 : 32767)), true);
  }
  const parts = [];
  for (let i = 0; i < bytes.length; i += 16384) {
    parts.push(String.fromCharCode(...bytes.subarray(i, i + 16384)));
  }
  return btoa(parts.join(""));
}

function release(stream: MediaStream) {
  for (const track of stream.getTracks()) track.stop();
}

export async function recordPrompt(signal: AbortSignal, ready: (stop: () => void) => void): Promise<string> {
  if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === "undefined" || typeof OfflineAudioContext === "undefined") {
    throw new Error("This computer can't record here. Check your microphone settings and update your system.");
  }
  let stream: MediaStream;
  try {
    stream = await navigator.mediaDevices.getUserMedia({
      audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true }, video: false,
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === "NotAllowedError") {
      throw new Error("Microphone access is off. Allow microphone access for OpenClose in your system settings and try again.");
    }
    throw new Error("I couldn't open your microphone. Check that it's connected and available.");
  }
  // A permission prompt can outlive the composer that requested it.
  if (signal.aborted) { release(stream); throw signal.reason; }

  let recording: Blob;
  let timer: number | undefined;
  let abort: (() => void) | undefined;
  try {
    const recorder = new MediaRecorder(stream);
    const chunks: Blob[] = [];
    const stop = () => {
      if (recorder.state !== "inactive") recorder.stop();
      release(stream);
    };
    recording = await new Promise<Blob>((resolve, reject) => {
      recorder.ondataavailable = (event) => { if (event.data.size) chunks.push(event.data); };
      recorder.onstop = () => resolve(new Blob(chunks, { type: recorder.mimeType }));
      recorder.onerror = () => reject(new Error("Recording failed"));
      recorder.start();
      timer = window.setTimeout(stop, maxSeconds * 1000);
      abort = () => { stop(); reject(signal.reason); };
      signal.addEventListener("abort", abort, { once: true });
      ready(stop);
    });
  } catch {
    throw new Error("Recording stopped. Check your microphone and try again.");
  } finally {
    window.clearTimeout(timer);
    if (abort) signal.removeEventListener("abort", abort);
    release(stream);
  }
  signal.throwIfAborted();
  try {
    // Browser recorders choose their own codecs and rates. Decode and
    // resample in memory so only 16 kHz mono PCM crosses the desktop bridge.
    const decoder = new OfflineAudioContext(1, 1, sampleRate);
    const audio = await decoder.decodeAudioData(await recording.arrayBuffer());
    return encodeSamples(audio.getChannelData(0).subarray(0, maxSeconds * sampleRate));
  } catch {
    throw new Error("I couldn't read that recording. Try speaking for a few seconds.");
  }
}
