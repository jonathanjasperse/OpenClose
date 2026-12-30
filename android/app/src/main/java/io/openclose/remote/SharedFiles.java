package io.openclose.remote;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import java.io.*;

// Lets another app read a file the user opens or shares with it, and lets the
// camera app write the photo it was asked for. It reaches two folders in the
// cache, and only an app that was handed an address can use that address.
public final class SharedFiles extends ContentProvider {
    static Uri uri(String path) { return new Uri.Builder().scheme("content").authority("io.openclose.remote.files").path(path).build(); }

    private File file(Uri uri) throws FileNotFoundException {
        String path = String.valueOf(uri.getPath());
        File cache = getContext().getCacheDir(), f = new File(cache,path);
        try {
            String real = f.getCanonicalPath(), base = cache.getCanonicalPath();
            if (!f.isFile() || !(real.startsWith(base+"/drive/") || real.startsWith(base+"/scan/"))) throw new FileNotFoundException();
        } catch (IOException e) { throw new FileNotFoundException(); }
        return f;
    }

    @Override public boolean onCreate() { return true; }
    @Override public ParcelFileDescriptor openFile(Uri uri, String mode) throws FileNotFoundException {
        File f = file(uri);
        // Only a photo is ever written.
        boolean photo = String.valueOf(uri.getPath()).startsWith("/scan/");
        return ParcelFileDescriptor.open(f,photo ? ParcelFileDescriptor.parseMode(mode) : ParcelFileDescriptor.MODE_READ_ONLY);
    }
    @Override public Cursor query(Uri uri, String[] columns, String where, String[] args, String order) {
        try {
            File f = file(uri);
            if (columns == null) columns = new String[]{OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE};
            Object[] row = new Object[columns.length];
            for (int i=0;i<columns.length;i++)
                row[i] = OpenableColumns.DISPLAY_NAME.equals(columns[i]) ? f.getName() : OpenableColumns.SIZE.equals(columns[i]) ? (Object)f.length() : null;
            MatrixCursor c = new MatrixCursor(columns,1);
            c.addRow(row);
            return c;
        } catch (FileNotFoundException e) { return null; }
    }
    @Override public String getType(Uri uri) { return Drive.mime(String.valueOf(uri.getLastPathSegment())); }
    @Override public Uri insert(Uri uri, ContentValues values) { throw new UnsupportedOperationException(); }
    @Override public int delete(Uri uri, String where, String[] args) { throw new UnsupportedOperationException(); }
    @Override public int update(Uri uri, ContentValues values, String where, String[] args) { throw new UnsupportedOperationException(); }
}
