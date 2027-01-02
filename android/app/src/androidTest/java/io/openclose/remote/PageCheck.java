package io.openclose.remote;

import android.app.Activity;
import android.app.Instrumentation;
import android.content.Intent;
import android.os.Looper;
import android.view.ViewGroup;

import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;

// Closing a project's page takes its view away. Ending its connections to the
// computer isn't allowed on the main thread, and once left the view in place.
final class PageCheck {
    static void run(Instrumentation test) throws Exception {
        Activity app = test.startActivitySync(new Intent(test.getTargetContext(),MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
        try {
            ProjectPage page = new ProjectPage(app,null,"p34555",0,(type,news) -> { });
            CountDownLatch ended = new CountDownLatch(1);
            page.open.add(() -> {
                if (Looper.myLooper() == Looper.getMainLooper()) throw new android.os.NetworkOnMainThreadException();
                ended.countDown();
            });
            int[] views = new int[3];
            RuntimeException[] wrong = new RuntimeException[1];
            test.runOnMainSync(() -> {
                ViewGroup all = app.findViewById(android.R.id.content);
                views[0] = all.getChildCount();
                page.show("/");
                views[1] = all.getChildCount();
                try { page.close(); } catch (RuntimeException e) { wrong[0] = e; }
                views[2] = all.getChildCount();
            });
            if (wrong[0] != null) throw new AssertionError("The page didn't close",wrong[0]);
            if (views[1] != views[0]+1 || views[2] != views[0]) throw new AssertionError("The closed page is still there");
            if (!ended.await(5,TimeUnit.SECONDS)) throw new AssertionError("Its connections weren't ended");
        } finally { test.runOnMainSync(app::finish); }
    }
}
