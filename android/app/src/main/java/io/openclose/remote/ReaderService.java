package io.openclose.remote;

import android.app.*;
import android.content.*;
import android.content.pm.ServiceInfo;
import android.media.*;
import android.media.session.MediaSession;
import android.media.session.PlaybackState;
import android.os.*;
import org.json.JSONObject;
import java.util.function.BiConsumer;

// All control and state transitions happen on the main thread. A started
// foreground service keeps speech independent of the Activity and Tailscale.
public final class ReaderService extends Service {
    private static final String CHANNEL="reader";
    private static final int NOTICE=104;
    private static final String LISTEN="listen", TOGGLE="toggle", STOP="stop";
    private static ReaderService active;
    private static String pendingText="", pendingId="";
    static BiConsumer<String,Object> notifyUI;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final Runnable timeout = this::finish;
    private String id="";
    private boolean paused, ready, robot;
    private int voice;
    private float speed;
    private AudioManager audio;
    private AudioFocusRequest focus;
    private PowerManager.WakeLock wake;
    private MediaSession session;
    private SpeechPlayer player;

    private static SharedPreferences prefs(Context c) { return c.getSharedPreferences("reader",MODE_PRIVATE); }

    static JSONObject state(Context c) {
        SharedPreferences p = prefs(c);
        ReaderService a=active;
        JSONObject json=new JSONObject();
        try {
            json.put("voice",p.getInt("voice",0)).put("speed",p.getFloat("speed",1f))
                .put("robot",p.getBoolean("robot",true)).put("auto",p.getBoolean("auto",false))
                .put("id",!pendingId.isEmpty() ? pendingId : a!=null ? a.id : "")
                .put("paused",a!=null && a.paused).put("ready",a!=null && a.ready);
        } catch (org.json.JSONException ignored) {}
        return json;
    }

    static void configure(Context c, JSONObject data) {
        prefs(c).edit().putInt("voice",Math.max(0,Math.min(3,data.optInt("voice",0))))
            .putFloat("speed",Math.max(.8f,Math.min(1.5f,(float)data.optDouble("speed",1))))
            .putBoolean("robot",data.optBoolean("robot",true))
            .putBoolean("auto",data.optBoolean("auto",false)).apply();
    }

    static void speak(Context c, String key, String text) {
        // Keep the reply out of system intents, the notification, and disk.
        pendingText=text;
        pendingId=key;
        try {
            c.startForegroundService(new Intent(c,ReaderService.class).setAction(LISTEN));
        } catch (RuntimeException e) {
            pendingText=pendingId="";
            throw e;
        }
    }

    static void stopReading() {
        pendingText=pendingId="";
        if (active!=null) active.finish();
    }

    static void toggle() { if (active!=null) active.setPaused(!active.paused); }

    private void update() {
        if (notifyUI!=null) notifyUI.accept("reader",state(this));
    }

    private final BroadcastReceiver unplugged = new BroadcastReceiver() {
        @Override public void onReceive(Context context,Intent intent) { setPaused(true); }
    };

    @Override public void onCreate() {
        super.onCreate();
        active=this;
        audio=getSystemService(AudioManager.class);
        focus=new AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
            .setAudioAttributes(SpeechPlayer.ATTRIBUTES).setWillPauseWhenDucked(true)
            .setOnAudioFocusChangeListener(change -> { if(change<0) setPaused(true); },main).build();
        wake=getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK,"OpenClose:ReadAloud");
        wake.setReferenceCounted(false);
        session=new MediaSession(this,"OpenClose");
        session.setCallback(new MediaSession.Callback() {
            @Override public void onPause() { setPaused(true); }
            @Override public void onPlay() { setPaused(false); }
            @Override public void onStop() { finish(); }
        });
        NotificationChannel channel=new NotificationChannel(CHANNEL,"Read aloud",NotificationManager.IMPORTANCE_LOW);
        channel.setSound(null,null);
        getSystemService(NotificationManager.class).createNotificationChannel(channel);
        IntentFilter filter=new IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY);
        if (Build.VERSION.SDK_INT>=33) registerReceiver(unplugged,filter,RECEIVER_NOT_EXPORTED);
        else registerReceiver(unplugged,filter);
    }

    private PendingIntent command(String action) {
        return PendingIntent.getService(this,0,new Intent(this,ReaderService.class).setAction(action),PendingIntent.FLAG_IMMUTABLE);
    }

    private void publish() {
        String title="OpenClose · "+Kokoro.NAMES[voice]+(robot?" · Robot":"");
        session.setMetadata(new MediaMetadata.Builder().putString(MediaMetadata.METADATA_KEY_TITLE,title).build());
        int status=paused ? PlaybackState.STATE_PAUSED : ready ? PlaybackState.STATE_PLAYING : PlaybackState.STATE_BUFFERING;
        session.setPlaybackState(new PlaybackState.Builder()
            .setActions(PlaybackState.ACTION_PAUSE|PlaybackState.ACTION_PLAY|PlaybackState.ACTION_PLAY_PAUSE|PlaybackState.ACTION_STOP)
            .setState(status,PlaybackState.PLAYBACK_POSITION_UNKNOWN,paused?0:speed).build());
        session.setActive(true);
        PendingIntent open=PendingIntent.getActivity(this,0,new Intent(this,MainActivity.class)
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP|Intent.FLAG_ACTIVITY_CLEAR_TOP),PendingIntent.FLAG_IMMUTABLE);
        Notification note=new Notification.Builder(this,CHANNEL)
            .setSmallIcon(R.drawable.ic_speech).setContentTitle(title)
            .setContentText(paused?"Paused":ready?"Reading aloud":"Preparing audio…")
            .setShowWhen(false).setOnlyAlertOnce(true).setOngoing(!paused).setContentIntent(open)
            .setDeleteIntent(command(STOP))
            .addAction(new Notification.Action.Builder(paused?android.R.drawable.ic_media_play:android.R.drawable.ic_media_pause,
                        paused?"Resume":"Pause",command(TOGGLE)).build())
            .addAction(new Notification.Action.Builder(android.R.drawable.ic_menu_close_clear_cancel,"Stop",command(STOP)).build())
            .setStyle(new Notification.MediaStyle().setMediaSession(session.getSessionToken()).setShowActionsInCompactView(0,1)).build();
        startForeground(NOTICE,note,ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK);
        update();
    }

    private void problem(String message) {
        if (notifyUI!=null) notifyUI.accept("failure",message);
    }

    private boolean focusAudio() {
        if(audio.requestAudioFocus(focus)!=AudioManager.AUDIOFOCUS_REQUEST_GRANTED) {
            problem("Another app is using audio. Try again when it finishes.");
            return false;
        }
        wake.acquire(60*60*1000L);
        return true;
    }

    private void setPaused(boolean value) {
        if (player==null || paused==value) return;
        if (!value && !focusAudio()) return;
        main.removeCallbacks(timeout);
        paused=value;
        player.pause(value);
        if(value) {
            releaseFocus();
            main.postDelayed(timeout,10*60*1000L);
        }
        publish();
    }

    @Override public int onStartCommand(Intent intent,int flags,int startId) {
        String action=intent==null ? "" : intent.getAction();
        if (TOGGLE.equals(action) && player!=null) toggle();
        else if (LISTEN.equals(action) && !pendingId.isEmpty()) {
            if (player!=null) player.stop();
            player=null;
            main.removeCallbacks(timeout);
            id=pendingId;
            String text=pendingText;
            pendingId=pendingText="";
            paused=ready=false;
            SharedPreferences p=prefs(this);
            voice=p.getInt("voice",0);
            speed=p.getFloat("speed",1f);
            robot=p.getBoolean("robot",true);
            publish(); // Android 15 requires foreground status before audio focus.
            if (!focusAudio()) { finish(); return START_NOT_STICKY; }
            try {
                player=new SpeechPlayer(getAssets(),text,voice,robot,speed,new SpeechPlayer.Listener() {
                    public void playing() {
                        if (player!=null) { ready=true; publish(); }
                    }
                    public void finished(String error) {
                        if (!error.isEmpty()) problem(error);
                        finish();
                    }
                });
            } catch (RuntimeException e) {
                problem("Couldn't start playback. Check your sound output and try again.");
                finish();
            }
        } else if (STOP.equals(action) || player==null) finish();
        return START_NOT_STICKY;
    }

    private void releaseFocus() {
        if (wake.isHeld()) wake.release();
        audio.abandonAudioFocusRequest(focus);
    }

    private void clear() {
        main.removeCallbacks(timeout);
        if(player!=null) player.stop();
        player=null;
        id="";
        paused=ready=false;
        session.setActive(false);
        releaseFocus();
        update();
    }

    private void finish() {
        clear();
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
    }

    @Override public void onDestroy() {
        if (active==this) active=null;
        clear();
        unregisterReceiver(unplugged);
        session.release();
        super.onDestroy();
    }
    @Override public IBinder onBind(Intent intent) { return null; }
}
