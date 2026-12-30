package io.openclose.remote;

import android.app.*;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.net.wifi.WifiManager;
import android.os.*;

// Keeps the app running while files are on their way, with how far they are in
// a notification. Drive does the work.
public final class TransferService extends Service {
    private static final String CHANNEL="transfers";
    private static final int NOTICE=105;
    private static final Handler main = new Handler(Looper.getMainLooper());
    private static TransferService active;
    private PowerManager.WakeLock wake;
    private WifiManager.WifiLock wifi;

    static void update() { main.post(() -> { if (active!=null) active.publish(); }); }

    @Override public void onCreate() {
        super.onCreate();
        active=this;
        getSystemService(NotificationManager.class).createNotificationChannel(
            new NotificationChannel(CHANNEL,"Drive transfers",NotificationManager.IMPORTANCE_LOW));
        wake=getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK,"OpenClose:Drive");
        wake.setReferenceCounted(false);
        wake.acquire(6*60*60*1000L);
        wifi=((WifiManager)getApplicationContext().getSystemService(WIFI_SERVICE)).createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF,"OpenClose:Drive");
        wifi.setReferenceCounted(false);
        wifi.acquire();
    }

    private void publish() {
        int[] now=Drive.progress();
        PendingIntent open=PendingIntent.getActivity(this,0,new Intent(this,MainActivity.class)
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP|Intent.FLAG_ACTIVITY_CLEAR_TOP),PendingIntent.FLAG_IMMUTABLE);
        // The names of files stay out of the lock screen.
        Notification note=new Notification.Builder(this,CHANNEL).setSmallIcon(R.drawable.ic_drive)
            .setContentTitle("OpenClose Drive").setContentText(now[0]==1?"1 file left":now[0]+" files left")
            .setProgress(100,now[1],now[1]==0).setOnlyAlertOnce(true).setOngoing(true).setShowWhen(false).setContentIntent(open).build();
        // Android wants to see this even from a service that is about to end.
        startForeground(NOTICE,note,ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        if (now[0]==0) finish();
    }

    private void finish() {
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
        active=null;
    }

    @Override public int onStartCommand(Intent intent,int flags,int startId) { active=this; publish(); return START_NOT_STICKY; }
    /** Android ends such a service after six hours. Transfers go on while the app is open. */
    @Override public void onTimeout(int startId,int type) { finish(); }
    @Override public void onDestroy() {
        if (active==this) active=null;
        if (wake.isHeld()) wake.release();
        if (wifi.isHeld()) wifi.release();
        super.onDestroy();
    }
    @Override public IBinder onBind(Intent intent) { return null; }
}
