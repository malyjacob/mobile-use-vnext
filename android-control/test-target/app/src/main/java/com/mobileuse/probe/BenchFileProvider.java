package com.mobileuse.probe;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import java.io.File;
import java.io.FileNotFoundException;
import java.io.IOException;
import java.util.List;
import java.util.Locale;

/**
 * Pure Android SDK read-only ContentProvider serving .ics seed files from
 * app-private {@code files/bench-ics/<filename>.ics} for controlled virtual
 * display calendar import.
 */
public final class BenchFileProvider extends ContentProvider {
    public static final String AUTHORITY = "com.mobileuse.probe.benchfiles";
    public static final String ICS_DIR_NAME = "bench-ics";
    public static final String MIME_TYPE_ICS = "text/calendar";

    private static final String[] DEFAULT_COLUMNS = new String[] {
        OpenableColumns.DISPLAY_NAME,
        OpenableColumns.SIZE
    };

    @Override
    public boolean onCreate() {
        return true;
    }

    @Override
    public String getType(Uri uri) {
        try {
            extractValidatedFilename(uri);
            return MIME_TYPE_ICS;
        } catch (RuntimeException e) {
            return null;
        }
    }

    @Override
    public Cursor query(
            Uri uri,
            String[] projection,
            String selection,
            String[] selectionArgs,
            String sortOrder) {
        File target = resolveTargetFile(uri);
        String[] cols = (projection != null && projection.length > 0)
                ? projection
                : DEFAULT_COLUMNS;
        MatrixCursor cursor = new MatrixCursor(cols, 1);
        if (!target.isFile()) {
            return cursor;
        }
        Object[] row = new Object[cols.length];
        for (int i = 0; i < cols.length; i++) {
            String col = cols[i];
            if (OpenableColumns.DISPLAY_NAME.equals(col)) {
                row[i] = target.getName();
            } else if (OpenableColumns.SIZE.equals(col)) {
                row[i] = Long.valueOf(target.length());
            } else if ("mime_type".equals(col)) {
                row[i] = MIME_TYPE_ICS;
            } else {
                row[i] = null;
            }
        }
        cursor.addRow(row);
        return cursor;
    }

    @Override
    public ParcelFileDescriptor openFile(Uri uri, String mode) throws FileNotFoundException {
        if (mode == null || !"r".equals(mode)) {
            throw new SecurityException("BenchFileProvider is strictly read-only");
        }
        File target = resolveTargetFile(uri);
        if (!target.isFile()) {
            throw new FileNotFoundException("ICS file not found");
        }
        return ParcelFileDescriptor.open(target, ParcelFileDescriptor.MODE_READ_ONLY);
    }

    @Override
    public Uri insert(Uri uri, ContentValues values) {
        throw new UnsupportedOperationException("BenchFileProvider is read-only");
    }

    @Override
    public int delete(Uri uri, String selection, String[] selectionArgs) {
        throw new UnsupportedOperationException("BenchFileProvider is read-only");
    }

    @Override
    public int update(Uri uri, ContentValues values, String selection, String[] selectionArgs) {
        throw new UnsupportedOperationException("BenchFileProvider is read-only");
    }

    private File resolveTargetFile(Uri uri) {
        Context context = getContext();
        if (context == null) {
            throw new IllegalStateException("Provider context unavailable");
        }
        String filename = extractValidatedFilename(uri);
        try {
            File baseDir = new File(context.getFilesDir(), ICS_DIR_NAME).getCanonicalFile();
            File target = new File(baseDir, filename).getCanonicalFile();
            File parent = target.getParentFile();
            if (parent == null || !baseDir.equals(parent)) {
                throw new SecurityException("Path traversal rejected");
            }
            return target;
        } catch (IOException e) {
            throw new SecurityException("Failed to canonicalize path", e);
        }
    }

    private static String extractValidatedFilename(Uri uri) {
        if (uri == null
                || !"content".equals(uri.getScheme())
                || !AUTHORITY.equals(uri.getAuthority())) {
            throw new IllegalArgumentException("Unsupported URI");
        }
        List<String> segments = uri.getPathSegments();
        if (segments == null || segments.size() != 1) {
            throw new SecurityException("Expected single filename segment");
        }
        return validateIcsFilename(segments.get(0));
    }

    static String validateIcsFilename(String filename) {
        if (filename == null
                || filename.isEmpty()
                || ".".equals(filename)
                || "..".equals(filename)
                || filename.indexOf('/') >= 0
                || filename.indexOf('\\') >= 0
                || filename.indexOf('\0') >= 0
                || filename.contains("..")) {
            throw new SecurityException("Invalid filename");
        }
        String lower = filename.toLowerCase(Locale.ROOT);
        if (!lower.endsWith(".ics") || lower.length() <= 4) {
            throw new SecurityException("Only .ics files are served");
        }
        return filename;
    }
}
