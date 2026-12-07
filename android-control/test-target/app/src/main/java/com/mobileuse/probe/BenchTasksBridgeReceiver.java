package com.mobileuse.probe;

import android.app.Activity;
import android.content.BroadcastReceiver;
import android.content.ContentResolver;
import android.content.ContentUris;
import android.content.ContentValues;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.net.Uri;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.StandardCopyOption;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Controlled O2 companion BroadcastReceiver (protected by {@code android.permission.DUMP})
 * for querying and seeding Tasks.org via its exported {@code content://org.tasks.api/v0/*}
 * ContentProvider (with OpenTasks fallback diagnostics) without touching shared external
 * storage or logging personal data.
 */
public final class BenchTasksBridgeReceiver extends BroadcastReceiver {
    public static final String ACTION_QUERY_TASKS = "com.mobileuse.probe.action.BENCH_QUERY_TASKS";
    public static final String ACTION_SEED_TASKS = "com.mobileuse.probe.action.BENCH_SEED_TASKS";
    public static final String ACTION_CREATE_LIST = "com.mobileuse.probe.action.BENCH_CREATE_LIST";
    public static final String ACTION_GRANT_ICS_URI = "com.mobileuse.probe.action.BENCH_GRANT_ICS_URI";

    public static final String EXTRA_SEED_JSON = "seed_json";
    public static final String EXTRA_LIST_NAME = "list_name";
    public static final String EXTRA_NAME_ALIAS = "name";
    public static final String EXTRA_INCLUDE_DELETED = "include_deleted";
    public static final String EXTRA_PROBE_OPENTASKS = "probe_opentasks";
    public static final String EXTRA_FILENAME = "filename";
    public static final String EXTRA_TARGET_PACKAGE = "target_package";
    public static final String DEFAULT_CALENDAR_PACKAGE = "org.fossify.calendar";

    public static final String PERMISSION_READ_TASKS = "org.tasks.permission.READ_TASKS";
    public static final String PERMISSION_WRITE_TASKS = "org.tasks.permission.WRITE_TASKS";

    public static final String SEED_FILENAME = "bench-tasks-seed.json";
    public static final String RESULT_FILENAME = "bench-tasks-result.json";

    // Tasks.org 15.14.2 exported CRUD API (TasksApiHiltProvider / TasksApiProvider)
    private static final Uri URI_V0_ACCOUNTS = Uri.parse("content://org.tasks.api/v0/accounts?limit=1000");
    private static final Uri URI_V0_LISTS = Uri.parse("content://org.tasks.api/v0/lists?limit=1000");
    private static final Uri URI_V0_LISTS_INSERT = Uri.parse("content://org.tasks.api/v0/lists");
    private static final Uri URI_V0_TASKS = Uri.parse("content://org.tasks.api/v0/tasks?limit=1000");
    private static final Uri URI_V0_TASKS_INSERT = Uri.parse("content://org.tasks.api/v0/tasks");

    // Legacy / sync-adapter OpenTasks provider (diagnostic fallback only)
    private static final Uri URI_OPENTASKS_LISTS = Uri.parse("content://org.tasks.opentasks/tasklists");
    private static final Uri URI_OPENTASKS_TASKS = Uri.parse("content://org.tasks.opentasks/tasks");

    private static final ExecutorService EXECUTOR = Executors.newSingleThreadExecutor();

    @Override
    public void onReceive(Context context, Intent intent) {
        if (context == null || intent == null) {
            return;
        }
        final Context appContext = context.getApplicationContext();
        final String action = intent.getAction();
        final PendingResult pending = goAsync();
        EXECUTOR.execute(() -> {
            JSONObject fullResult = new JSONObject();
            JSONObject summary = new JSONObject();
            try {
                fullResult.put("action", action != null ? action : "");
                summary.put("action", action != null ? action : "");
                summary.put("result_file", "files/" + RESULT_FILENAME);

                if (ACTION_QUERY_TASKS.equals(action)) {
                    boolean includeDeleted = intent.getBooleanExtra(EXTRA_INCLUDE_DELETED, false);
                    boolean probeOpenTasks = intent.getBooleanExtra(EXTRA_PROBE_OPENTASKS, false);
                    handleQueryTasks(appContext, includeDeleted, probeOpenTasks, fullResult, summary);
                } else if (ACTION_SEED_TASKS.equals(action)) {
                    String seedJsonExtra = intent.getStringExtra(EXTRA_SEED_JSON);
                    handleSeedTasks(appContext, seedJsonExtra, fullResult, summary);
                } else if (ACTION_CREATE_LIST.equals(action)) {
                    String listName = intent.getStringExtra(EXTRA_LIST_NAME);
                    if (listName == null || listName.trim().isEmpty()) {
                        listName = intent.getStringExtra(EXTRA_NAME_ALIAS);
                    }
                    handleCreateList(appContext, listName, fullResult, summary);
                } else if (ACTION_GRANT_ICS_URI.equals(action)) {
                    String filename = intent.getStringExtra(EXTRA_FILENAME);
                    String targetPackage = intent.getStringExtra(EXTRA_TARGET_PACKAGE);
                    handleGrantIcsUri(appContext, filename, targetPackage, fullResult, summary);
                } else {
                    setError(fullResult, summary, "unsupported_action",
                            "Unknown broadcast action");
                }
            } catch (Throwable t) {
                try {
                    setError(fullResult, summary, "internal_error",
                            t.getClass().getSimpleName() + ": " + safeMsg(t));
                } catch (JSONException ignored) {
                }
            }

            try {
                writeResultAtomically(appContext, fullResult);
            } catch (IOException e) {
                try {
                    summary.put("ok", false);
                    summary.put("error", "result_write_failed");
                    summary.put("detail", safeMsg(e));
                } catch (JSONException ignored) {
                }
            }

            pending.setResultCode(Activity.RESULT_OK);
            pending.setResultData(summary.toString());
            pending.finish();
        });
    }

    private static void handleQueryTasks(
            Context context,
            boolean includeDeleted,
            boolean probeOpenTasks,
            JSONObject fullResult,
            JSONObject summary) throws JSONException {
        if (!hasPermission(context, PERMISSION_READ_TASKS)) {
            setError(fullResult, summary, "missing_permission", PERMISSION_READ_TASKS);
            return;
        }
        ContentResolver resolver = context.getContentResolver();
        JSONObject diagnostics = new JSONObject();
        QueryResult qr = queryAllState(resolver, includeDeleted, probeOpenTasks, diagnostics);
        fullResult.put("diagnostics", diagnostics);
        if (!qr.ok) {
            setError(fullResult, summary, qr.errorCode, qr.errorDetail);
            return;
        }
        populateStateJson(fullResult, summary, qr);
        fullResult.put("ok", true);
        summary.put("ok", true);
    }

    private static void handleCreateList(
            Context context,
            String rawListName,
            JSONObject fullResult,
            JSONObject summary) throws JSONException {
        if (!hasPermission(context, PERMISSION_READ_TASKS)) {
            setError(fullResult, summary, "missing_permission", PERMISSION_READ_TASKS);
            return;
        }
        if (!hasPermission(context, PERMISSION_WRITE_TASKS)) {
            setError(fullResult, summary, "missing_permission", PERMISSION_WRITE_TASKS);
            return;
        }
        String listName = rawListName != null ? rawListName.trim() : "";
        if (listName.isEmpty()) {
            setError(fullResult, summary, "invalid_argument", "Missing list_name extra");
            return;
        }

        ContentResolver resolver = context.getContentResolver();
        JSONObject diagnostics = new JSONObject();
        fullResult.put("diagnostics", diagnostics);

        List<AccountRecord> accounts = new ArrayList<>();
        readV0Accounts(resolver, accounts, diagnostics);
        List<ListRecord> existingLists = new ArrayList<>();
        if (!readV0Lists(resolver, existingLists, null, diagnostics)) {
            setError(fullResult, summary, "provider_unavailable",
                    diagnostics.optString("v0_lists_error", "Failed to query org.tasks.api/v0/lists"));
            return;
        }

        EnsureListResult ensured;
        try {
            ensured = ensureV0List(resolver, listName, accounts, existingLists, diagnostics);
        } catch (RuntimeException e) {
            setError(fullResult, summary, "create_list_failed",
                    e.getClass().getSimpleName() + ": " + safeMsg(e));
            return;
        }

        QueryResult qr = queryAllState(resolver, false, false, diagnostics);
        if (!qr.ok) {
            setError(fullResult, summary, qr.errorCode, qr.errorDetail);
            return;
        }
        populateStateJson(fullResult, summary, qr);
        fullResult.put("ok", true);
        fullResult.put("list_id", ensured.id);
        fullResult.put("list_name", listName);
        fullResult.put("created", ensured.created);

        summary.put("ok", true);
        summary.put("list_id", ensured.id);
        summary.put("created", ensured.created);
    }

    private static void handleSeedTasks(
            Context context,
            String seedJsonExtra,
            JSONObject fullResult,
            JSONObject summary) throws JSONException {
        if (!hasPermission(context, PERMISSION_READ_TASKS)) {
            setError(fullResult, summary, "missing_permission", PERMISSION_READ_TASKS);
            return;
        }
        if (!hasPermission(context, PERMISSION_WRITE_TASKS)) {
            setError(fullResult, summary, "missing_permission", PERMISSION_WRITE_TASKS);
            return;
        }

        String seedRaw = seedJsonExtra;
        if (seedRaw == null || seedRaw.trim().isEmpty()) {
            File seedFile = new File(context.getFilesDir(), SEED_FILENAME);
            if (!seedFile.isFile()) {
                setError(fullResult, summary, "missing_seed_file",
                        "files/" + SEED_FILENAME + " not found and seed_json extra absent");
                return;
            }
            try {
                seedRaw = readFileUtf8(seedFile);
            } catch (IOException e) {
                setError(fullResult, summary, "seed_read_failed", safeMsg(e));
                return;
            }
        }

        JSONObject seedObj;
        try {
            seedObj = new JSONObject(seedRaw);
        } catch (JSONException e) {
            setError(fullResult, summary, "invalid_seed_json", safeMsg(e));
            return;
        }

        ContentResolver resolver = context.getContentResolver();
        JSONObject diagnostics = new JSONObject();
        fullResult.put("diagnostics", diagnostics);

        List<AccountRecord> accounts = new ArrayList<>();
        readV0Accounts(resolver, accounts, diagnostics);
        List<ListRecord> existingLists = new ArrayList<>();
        if (!readV0Lists(resolver, existingLists, null, diagnostics)) {
            setError(fullResult, summary, "provider_unavailable",
                    diagnostics.optString("v0_lists_error", "Failed to query org.tasks.api/v0/lists"));
            return;
        }

        int createdLists = 0;
        JSONArray listsSpec = seedObj.optJSONArray("lists");
        if (listsSpec != null) {
            for (int i = 0; i < listsSpec.length(); i++) {
                Object entry = listsSpec.opt(i);
                String listName = null;
                if (entry instanceof String) {
                    listName = ((String) entry).trim();
                } else if (entry instanceof JSONObject) {
                    listName = ((JSONObject) entry).optString("name", "").trim();
                }
                if (listName != null && !listName.isEmpty()) {
                    try {
                        EnsureListResult res = ensureV0List(resolver, listName, accounts, existingLists, diagnostics);
                        if (res.created) {
                            createdLists++;
                        }
                    } catch (RuntimeException e) {
                        setError(fullResult, summary, "seed_list_failed",
                                e.getClass().getSimpleName() + ": " + safeMsg(e));
                        return;
                    }
                }
            }
        }

        JSONArray tasksSpec = seedObj.optJSONArray("tasks");
        int insertedTasks = 0;
        if (tasksSpec != null && tasksSpec.length() > 0) {
            long defaultListId = existingLists.isEmpty() ? -1L : existingLists.get(0).id;
            for (int i = 0; i < tasksSpec.length(); i++) {
                JSONObject taskObj = tasksSpec.optJSONObject(i);
                if (taskObj == null) {
                    setError(fullResult, summary, "invalid_task_entry",
                            "Task entry at index " + i + " is not an object");
                    return;
                }
                String title = taskObj.optString("title", "").trim();
                if (title.isEmpty()) {
                    setError(fullResult, summary, "invalid_task_entry",
                            "Task entry at index " + i + " missing non-empty title");
                    return;
                }
                String targetListName = taskObj.optString("list", "").trim();
                long listId = defaultListId;
                if (!targetListName.isEmpty()) {
                    try {
                        EnsureListResult res = ensureV0List(resolver, targetListName, accounts, existingLists, diagnostics);
                        if (res.created) {
                            createdLists++;
                        }
                        listId = res.id;
                        if (defaultListId < 0) {
                            defaultListId = listId;
                        }
                    } catch (RuntimeException e) {
                        setError(fullResult, summary, "seed_list_failed",
                                e.getClass().getSimpleName() + ": " + safeMsg(e));
                        return;
                    }
                }
                // Note: if listId < 0 (no existing list and task omitted "list"),
                // insertV0Task omits list_id so Tasks.org resolves/creates its default list.

                try {
                    insertV0Task(resolver, taskObj, listId);
                    insertedTasks++;
                    if (defaultListId < 0) {
                        accounts.clear();
                        readV0Accounts(resolver, accounts, diagnostics);
                        List<ListRecord> refreshed = new ArrayList<>();
                        if (readV0Lists(resolver, refreshed, null, diagnostics) && !refreshed.isEmpty()) {
                            existingLists.clear();
                            existingLists.addAll(refreshed);
                            defaultListId = existingLists.get(0).id;
                        }
                    }
                } catch (RuntimeException e) {
                    setError(fullResult, summary, "seed_task_failed",
                            "index=" + i + " " + e.getClass().getSimpleName() + ": " + safeMsg(e));
                    return;
                }
            }
        }

        QueryResult qr = queryAllState(resolver, false, false, diagnostics);
        if (!qr.ok) {
            setError(fullResult, summary, qr.errorCode, qr.errorDetail);
            return;
        }
        populateStateJson(fullResult, summary, qr);
        fullResult.put("ok", true);
        fullResult.put("created_lists", createdLists);
        fullResult.put("inserted_tasks", insertedTasks);

        summary.put("ok", true);
        summary.put("created_lists", createdLists);
        summary.put("inserted_tasks", insertedTasks);
    }

    private static void handleGrantIcsUri(
            Context context,
            String rawFilename,
            String rawTargetPackage,
            JSONObject fullResult,
            JSONObject summary) throws JSONException {
        String filename = rawFilename != null ? rawFilename.trim() : "";
        try {
            filename = BenchFileProvider.validateIcsFilename(filename);
        } catch (RuntimeException e) {
            setError(fullResult, summary, "invalid_filename", safeMsg(e));
            return;
        }
        String targetPackage = (rawTargetPackage != null && !rawTargetPackage.trim().isEmpty())
                ? rawTargetPackage.trim()
                : DEFAULT_CALENDAR_PACKAGE;
        Uri uri = Uri.parse("content://" + BenchFileProvider.AUTHORITY + "/" + filename);
        try {
            context.grantUriPermission(targetPackage, uri, Intent.FLAG_GRANT_READ_URI_PERMISSION);
        } catch (RuntimeException e) {
            setError(fullResult, summary, "grant_uri_failed",
                    e.getClass().getSimpleName() + ": " + safeMsg(e));
            return;
        }
        fullResult.put("ok", true);
        fullResult.put("uri", uri.toString());
        fullResult.put("target_package", targetPackage);
        summary.put("ok", true);
        summary.put("uri", uri.toString());
        summary.put("target_package", targetPackage);
    }

    private static void insertV0Task(
            ContentResolver resolver,
            JSONObject taskObj,
            long listId) {
        String title = taskObj.optString("title", "").trim();
        String notes = taskObj.optString("notes", "");
        String priority = normalizePriorityInput(taskObj.opt("priority"));
        long dueMs = taskObj.optLong("due_ms", 0L);
        boolean allDay = taskObj.optBoolean("all_day", false);
        long completedMs = taskObj.optLong("completed_ms", 0L);

        ContentValues cv = new ContentValues();
        cv.put("title", title);
        if (listId >= 0) {
            cv.put("list_id", Long.valueOf(listId));
        }
        if (!notes.isEmpty()) {
            cv.put("notes", notes);
        }
        cv.put("priority", priority);
        if (dueMs > 0L) {
            cv.put("due_date", Long.valueOf(dueMs));
            cv.put("due_all_day", Boolean.valueOf(allDay));
        }
        if (completedMs > 0L) {
            cv.put("completed_at", Long.valueOf(completedMs));
        }

        Uri inserted = resolver.insert(URI_V0_TASKS_INSERT, cv);
        if (inserted == null) {
            throw new IllegalStateException("ContentResolver.insert returned null for org.tasks.api/v0/tasks");
        }
    }

    private static EnsureListResult ensureV0List(
            ContentResolver resolver,
            String listName,
            List<AccountRecord> accounts,
            List<ListRecord> existingLists,
            JSONObject diagnostics) throws JSONException {
        for (ListRecord rec : existingLists) {
            if (listName.equals(rec.name)) {
                return new EnsureListResult(rec.id, false);
            }
        }

        long accountId = resolveLocalAccountId(accounts, existingLists);
        if (accountId < 0) {
            // Freshly cleared Tasks.org has no caldav_accounts row until getOrCreateDefaultListFilter
            // runs via a task insert without list_id; bootstrap and immediately delete a dummy task.
            bootstrapDefaultLocalAccount(resolver, accounts, existingLists, diagnostics);
            for (ListRecord rec : existingLists) {
                if (listName.equals(rec.name)) {
                    return new EnsureListResult(rec.id, false);
                }
            }
            accountId = resolveLocalAccountId(accounts, existingLists);
            if (accountId < 0) {
                throw new IllegalStateException("No account_id available in org.tasks.api/v0/accounts");
            }
        }

        ContentValues cv = new ContentValues();
        cv.put("title", listName);
        cv.put("account_id", Long.valueOf(accountId));
        Uri inserted = resolver.insert(URI_V0_LISTS_INSERT, cv);
        if (inserted == null) {
            throw new IllegalStateException("ContentResolver.insert returned null for org.tasks.api/v0/lists");
        }

        long id = -1L;
        try {
            id = ContentUris.parseId(inserted);
        } catch (NumberFormatException ignored) {
        }

        List<ListRecord> refreshed = new ArrayList<>();
        readV0Lists(resolver, refreshed, null, diagnostics);
        existingLists.clear();
        existingLists.addAll(refreshed);
        if (id < 0) {
            for (ListRecord rec : existingLists) {
                if (listName.equals(rec.name)) {
                    id = rec.id;
                    break;
                }
            }
        }
        return new EnsureListResult(id, true);
    }

    private static void bootstrapDefaultLocalAccount(
            ContentResolver resolver,
            List<AccountRecord> accounts,
            List<ListRecord> existingLists,
            JSONObject diagnostics) throws JSONException {
        ContentValues dummy = new ContentValues();
        dummy.put("title", "__bench_bootstrap__");
        Uri dummyUri = resolver.insert(URI_V0_TASKS_INSERT, dummy);
        if (dummyUri != null) {
            try {
                resolver.delete(dummyUri, null, null);
            } catch (RuntimeException e) {
                diagnostics.put("bootstrap_delete_error",
                        e.getClass().getSimpleName() + ": " + safeMsg(e));
            }
        }
        accounts.clear();
        readV0Accounts(resolver, accounts, diagnostics);
        existingLists.clear();
        readV0Lists(resolver, existingLists, null, diagnostics);
        diagnostics.put("bootstrapped_local_account", !accounts.isEmpty());
    }

    private static long resolveLocalAccountId(List<AccountRecord> accounts, List<ListRecord> lists) {
        for (AccountRecord acc : accounts) {
            if ("local".equalsIgnoreCase(acc.type) && acc.id >= 0) {
                return acc.id;
            }
        }
        for (AccountRecord acc : accounts) {
            if (acc.id >= 0) {
                return acc.id;
            }
        }
        for (ListRecord lr : lists) {
            if (lr.accountId >= 0) {
                return lr.accountId;
            }
        }
        return -1L;
    }

    private static QueryResult queryAllState(
            ContentResolver resolver,
            boolean includeDeleted,
            boolean probeOpenTasks,
            JSONObject diagnostics) throws JSONException {
        QueryResult res = new QueryResult();
        readV0Accounts(resolver, res.accounts, diagnostics);

        List<String> listCols = new ArrayList<>();
        boolean listsOk = readV0Lists(resolver, res.lists, listCols, diagnostics);

        List<String> taskCols = new ArrayList<>();
        boolean tasksOk = readTasksFromUri(
                resolver,
                URI_V0_TASKS,
                "org.tasks.api",
                includeDeleted,
                res.lists,
                res.tasks,
                taskCols,
                res,
                diagnostics,
                "v0_tasks_error");

        if (listsOk && tasksOk) {
            res.ok = true;
            res.provider = "org.tasks.api";
            res.listColumns = listCols;
            res.taskColumns = taskCols;
        } else {
            // Fallback diagnostic read on org.tasks.opentasks if org.tasks.api fails
            List<ListRecord> otLists = new ArrayList<>();
            List<String> otListCols = new ArrayList<>();
            boolean otListsOk = readGenericLists(resolver, URI_OPENTASKS_LISTS, otLists, otListCols,
                    diagnostics, "opentasks_lists_error");
            List<TaskRecord> otTasks = new ArrayList<>();
            List<String> otTaskCols = new ArrayList<>();
            QueryResult otMeta = new QueryResult();
            boolean otTasksOk = readTasksFromUri(
                    resolver,
                    URI_OPENTASKS_TASKS,
                    "org.tasks.opentasks",
                    includeDeleted,
                    otLists,
                    otTasks,
                    otTaskCols,
                    otMeta,
                    diagnostics,
                    "opentasks_tasks_error");
            if (otListsOk && otTasksOk) {
                res.ok = true;
                res.provider = "org.tasks.opentasks";
                res.lists.clear();
                res.lists.addAll(otLists);
                res.listColumns = otListCols;
                res.tasks.clear();
                res.tasks.addAll(otTasks);
                res.taskColumns = otTaskCols;
                res.deletedCount = otMeta.deletedCount;
            } else {
                res.ok = false;
                res.errorCode = "provider_query_failed";
                res.errorDetail = diagnostics.optString("v0_tasks_error",
                        diagnostics.optString("v0_lists_error", "Tasks provider unavailable"));
                return res;
            }
        }

        if (probeOpenTasks && "org.tasks.api".equals(res.provider)) {
            JSONObject otProbe = new JSONObject();
            probeUriSchema(resolver, URI_OPENTASKS_LISTS, "tasklists", otProbe);
            probeUriSchema(resolver, URI_OPENTASKS_TASKS, "tasks", otProbe);
            diagnostics.put("opentasks_probe", otProbe);
        }
        return res;
    }

    private static void probeUriSchema(
            ContentResolver resolver,
            Uri uri,
            String key,
            JSONObject out) throws JSONException {
        JSONObject info = new JSONObject();
        try (Cursor c = resolver.query(uri, null, null, null, null)) {
            if (c == null) {
                info.put("cursor", "null");
            } else {
                info.put("row_count", c.getCount());
                info.put("columns", new JSONArray(Arrays.asList(c.getColumnNames())));
            }
        } catch (RuntimeException e) {
            info.put("error", e.getClass().getSimpleName() + ": " + safeMsg(e));
        }
        out.put(key, info);
    }

    private static boolean readV0Accounts(
            ContentResolver resolver,
            List<AccountRecord> outAccounts,
            JSONObject diagnostics) throws JSONException {
        try (Cursor c = resolver.query(URI_V0_ACCOUNTS, null, null, null, null)) {
            if (c == null) {
                diagnostics.put("v0_accounts_error", "query returned null cursor for " + URI_V0_ACCOUNTS);
                return false;
            }
            int idIdx = colIndex(c, "_id", "id");
            int typeIdx = colIndex(c, "type");
            int nameIdx = colIndex(c, "name");
            while (c.moveToNext()) {
                AccountRecord acc = new AccountRecord();
                acc.id = getLong(c, idIdx, -1L);
                acc.type = getString(c, typeIdx, "");
                acc.name = getString(c, nameIdx, "");
                outAccounts.add(acc);
            }
            return true;
        } catch (RuntimeException e) {
            diagnostics.put("v0_accounts_error", e.getClass().getSimpleName() + ": " + safeMsg(e));
            return false;
        }
    }

    private static boolean readV0Lists(
            ContentResolver resolver,
            List<ListRecord> outLists,
            List<String> outColumns,
            JSONObject diagnostics) throws JSONException {
        return readGenericLists(resolver, URI_V0_LISTS, outLists, outColumns,
                diagnostics, "v0_lists_error");
    }

    private static boolean readGenericLists(
            ContentResolver resolver,
            Uri uri,
            List<ListRecord> outLists,
            List<String> outColumns,
            JSONObject diagnostics,
            String errorKey) throws JSONException {
        try (Cursor c = resolver.query(uri, null, null, null, null)) {
            if (c == null) {
                diagnostics.put(errorKey, "query returned null cursor for " + uri);
                return false;
            }
            if (outColumns != null) {
                outColumns.addAll(Arrays.asList(c.getColumnNames()));
            }
            int idIdx = colIndex(c, "_id", "id");
            int nameIdx = colIndex(c, "title", "list_name", "name");
            int accountIdIdx = colIndex(c, "account_id");
            int acctNameIdx = colIndex(c, "account_name");
            int acctTypeIdx = colIndex(c, "account_type");
            while (c.moveToNext()) {
                ListRecord rec = new ListRecord();
                rec.id = getLong(c, idIdx, -1L);
                rec.name = getString(c, nameIdx, "");
                rec.accountId = getLong(c, accountIdIdx, -1L);
                rec.accountName = getString(c, acctNameIdx, "");
                rec.accountType = getString(c, acctTypeIdx, "");
                outLists.add(rec);
            }
            return true;
        } catch (RuntimeException e) {
            diagnostics.put(errorKey, e.getClass().getSimpleName() + ": " + safeMsg(e));
            return false;
        }
    }

    private static boolean readTasksFromUri(
            ContentResolver resolver,
            Uri uri,
            String providerName,
            boolean includeDeleted,
            List<ListRecord> lists,
            List<TaskRecord> outTasks,
            List<String> outColumns,
            QueryResult metaOut,
            JSONObject diagnostics,
            String errorKey) throws JSONException {
        Map<Long, String> listNames = new LinkedHashMap<>();
        for (ListRecord rec : lists) {
            listNames.put(Long.valueOf(rec.id), rec.name);
        }

        try (Cursor c = resolver.query(uri, null, null, null, null)) {
            if (c == null) {
                diagnostics.put(errorKey, "query returned null cursor for " + uri);
                return false;
            }
            String[] colNames = c.getColumnNames();
            if (outColumns != null) {
                outColumns.addAll(Arrays.asList(colNames));
            }
            int idIdx = colIndex(c, "_id", "id");
            int titleIdx = colIndex(c, "title");
            int notesIdx = colIndex(c, "notes", "description");
            int prioIdx = colIndex(c, "priority", "importance");
            String prioColName = prioIdx >= 0 ? colNames[prioIdx] : "";
            int dueIdx = colIndex(c, "due_date", "due", "dueDate");
            int completedIdx = colIndex(c, "completed_at", "completed");
            int statusIdx = colIndex(c, "status");
            int listIdIdx = colIndex(c, "list_id", "calendar_id", "cdl_id");
            int deletedIdx = colIndex(c, "_deleted", "deleted");

            while (c.moveToNext()) {
                long deletedVal = getLong(c, deletedIdx, 0L);
                if (!includeDeleted && deletedVal != 0L) {
                    metaOut.deletedCount++;
                    continue;
                }
                TaskRecord tr = new TaskRecord();
                tr.id = getLong(c, idIdx, -1L);
                tr.title = getString(c, titleIdx, "");
                tr.notes = getString(c, notesIdx, "");
                readPriorityFromCursor(c, prioIdx, providerName, prioColName, tr);
                tr.due = getLong(c, dueIdx, 0L);
                tr.completed = getLong(c, completedIdx, 0L);
                Integer status = getIntOrNull(c, statusIdx);
                tr.isCompleted = (tr.completed > 0L) || (status != null && status.intValue() == 2);
                tr.listId = getLong(c, listIdIdx, -1L);
                String resolvedListName = listNames.get(Long.valueOf(tr.listId));
                tr.listName = resolvedListName != null ? resolvedListName : "";
                tr.deleted = deletedVal;
                outTasks.add(tr);
            }
            return true;
        } catch (RuntimeException e) {
            diagnostics.put(errorKey, e.getClass().getSimpleName() + ": " + safeMsg(e));
            return false;
        }
    }

    private static void readPriorityFromCursor(
            Cursor c,
            int idx,
            String providerName,
            String colName,
            TaskRecord out) {
        if (idx < 0 || c.isNull(idx)) {
            out.priority = "none";
            out.priorityRaw = JSONObject.NULL;
            return;
        }
        int fieldType = c.getType(idx);
        if (fieldType == Cursor.FIELD_TYPE_STRING) {
            String rawStr = c.getString(idx);
            out.priorityRaw = rawStr != null ? rawStr : JSONObject.NULL;
            String norm = normalizePriorityString(rawStr);
            if (!"unknown".equals(norm)) {
                out.priority = norm;
                return;
            }
            try {
                int parsed = Integer.parseInt(rawStr != null ? rawStr.trim() : "");
                out.priority = normalizePriorityInt(Integer.valueOf(parsed), providerName, colName);
                return;
            } catch (NumberFormatException ignored) {
                out.priority = "unknown";
                return;
            }
        }
        Integer rawInt = getIntOrNull(c, idx);
        out.priorityRaw = rawInt != null ? rawInt : JSONObject.NULL;
        out.priority = normalizePriorityInt(rawInt, providerName, colName);
    }

    private static void populateStateJson(
            JSONObject fullResult,
            JSONObject summary,
            QueryResult qr) throws JSONException {
        fullResult.put("provider", qr.provider);
        fullResult.put("list_columns", new JSONArray(qr.listColumns));
        fullResult.put("task_columns", new JSONArray(qr.taskColumns));
        fullResult.put("deleted_count", qr.deletedCount);

        JSONArray accountsArr = new JSONArray();
        for (AccountRecord acc : qr.accounts) {
            JSONObject obj = new JSONObject();
            obj.put("id", acc.id);
            obj.put("type", acc.type);
            obj.put("name", acc.name);
            accountsArr.put(obj);
        }
        fullResult.put("accounts", accountsArr);

        JSONArray listsArr = new JSONArray();
        for (ListRecord rec : qr.lists) {
            JSONObject obj = new JSONObject();
            obj.put("id", rec.id);
            obj.put("name", rec.name);
            obj.put("account_id", rec.accountId);
            obj.put("account_name", rec.accountName);
            obj.put("account_type", rec.accountType);
            listsArr.put(obj);
        }
        fullResult.put("lists", listsArr);

        JSONArray tasksArr = new JSONArray();
        for (TaskRecord tr : qr.tasks) {
            JSONObject obj = new JSONObject();
            obj.put("id", tr.id);
            obj.put("title", tr.title);
            obj.put("priority", tr.priority);
            obj.put("priority_raw", tr.priorityRaw);
            obj.put("due", tr.due);
            obj.put("completed", tr.completed);
            obj.put("is_completed", tr.isCompleted);
            obj.put("notes", tr.notes);
            obj.put("list_id", tr.listId);
            obj.put("list_name", tr.listName);
            obj.put("deleted", tr.deleted);
            tasksArr.put(obj);
        }
        fullResult.put("tasks", tasksArr);

        summary.put("provider", qr.provider);
        summary.put("list_count", qr.lists.size());
        summary.put("task_count", qr.tasks.size());
    }

    private static String normalizePriorityInput(Object value) {
        if (value == null || value == JSONObject.NULL) {
            return "none";
        }
        if (value instanceof Number) {
            int v = ((Number) value).intValue();
            // Accept either OpenTasks (0=none,1=high,5=medium,9=low) or Tasks.org internal (0..3)
            if (v == 1) {
                return "high";
            }
            if (v == 5) {
                return "medium";
            }
            if (v == 9 || v == 2) {
                return "low";
            }
            return "none";
        }
        String norm = normalizePriorityString(String.valueOf(value));
        return "unknown".equals(norm) ? "none" : norm;
    }

    private static String normalizePriorityString(String raw) {
        if (raw == null) {
            return "none";
        }
        String s = raw.trim().toLowerCase(Locale.ROOT);
        switch (s) {
            case "high":
                return "high";
            case "medium":
                return "medium";
            case "low":
                return "low";
            case "none":
            case "":
                return "none";
            default:
                return "unknown";
        }
    }

    private static String normalizePriorityInt(
            Integer raw,
            String providerName,
            String columnName) {
        if (raw == null) {
            return "none";
        }
        int v = raw.intValue();
        if ("importance".equals(columnName) || "org.tasks.api".equals(providerName)) {
            switch (v) {
                case 0:
                    return "high";
                case 1:
                    return "medium";
                case 2:
                    return "low";
                case 3:
                    return "none";
                default:
                    return "unknown";
            }
        }
        // OpenTasks RFC 5545 priority: 0=none, 1..4=high, 5=medium, 6..9=low
        if (v == 0) {
            return "none";
        }
        if (v >= 1 && v <= 4) {
            return "high";
        }
        if (v == 5) {
            return "medium";
        }
        if (v >= 6 && v <= 9) {
            return "low";
        }
        return "unknown";
    }

    private static boolean hasPermission(Context context, String permission) {
        return context.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED;
    }

    private static int colIndex(Cursor c, String... candidates) {
        for (String name : candidates) {
            int idx = c.getColumnIndex(name);
            if (idx >= 0) {
                return idx;
            }
        }
        return -1;
    }

    private static long getLong(Cursor c, int idx, long fallback) {
        if (idx < 0 || c.isNull(idx)) {
            return fallback;
        }
        try {
            if (c.getType(idx) == Cursor.FIELD_TYPE_STRING) {
                String s = c.getString(idx);
                if (s == null || s.trim().isEmpty()) {
                    return fallback;
                }
                return Long.parseLong(s.trim());
            }
            return c.getLong(idx);
        } catch (RuntimeException e) {
            return fallback;
        }
    }

    private static Integer getIntOrNull(Cursor c, int idx) {
        if (idx < 0 || c.isNull(idx)) {
            return null;
        }
        try {
            return Integer.valueOf(c.getInt(idx));
        } catch (RuntimeException e) {
            return null;
        }
    }

    private static String getString(Cursor c, int idx, String fallback) {
        if (idx < 0 || c.isNull(idx)) {
            return fallback;
        }
        try {
            String val = c.getString(idx);
            return val != null ? val : fallback;
        } catch (RuntimeException e) {
            return fallback;
        }
    }

    private static void setError(
            JSONObject fullResult,
            JSONObject summary,
            String errorCode,
            String detail) throws JSONException {
        fullResult.put("ok", false);
        fullResult.put("error", errorCode);
        fullResult.put("detail", detail != null ? detail : "");

        summary.put("ok", false);
        summary.put("error", errorCode);
        summary.put("detail", detail != null ? detail : "");
    }

    private static String safeMsg(Throwable t) {
        String msg = t.getMessage();
        return msg != null ? msg : "";
    }

    private static String readFileUtf8(File file) throws IOException {
        ByteArrayOutputStream baos = new ByteArrayOutputStream();
        byte[] buf = new byte[4096];
        try (FileInputStream fis = new FileInputStream(file)) {
            int n;
            while ((n = fis.read(buf)) >= 0) {
                baos.write(buf, 0, n);
            }
        }
        return new String(baos.toByteArray(), StandardCharsets.UTF_8);
    }

    private static void writeResultAtomically(Context context, JSONObject payload) throws IOException {
        File dir = context.getFilesDir();
        if (!dir.exists()) {
            dir.mkdirs();
        }
        File target = new File(dir, RESULT_FILENAME);
        File tmp = new File(dir, RESULT_FILENAME + ".tmp");
        byte[] bytes = payload.toString().getBytes(StandardCharsets.UTF_8);
        try (FileOutputStream fos = new FileOutputStream(tmp)) {
            fos.write(bytes);
            fos.flush();
            fos.getFD().sync();
        }
        try {
            Files.move(tmp.toPath(), target.toPath(),
                    StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE);
        } catch (IOException atomicUnsupported) {
            Files.move(tmp.toPath(), target.toPath(), StandardCopyOption.REPLACE_EXISTING);
        }
    }

    private static final class AccountRecord {
        long id = -1L;
        String type = "";
        String name = "";
    }

    private static final class ListRecord {
        long id;
        String name = "";
        long accountId = -1L;
        String accountName = "";
        String accountType = "";
    }

    private static final class TaskRecord {
        long id;
        String title = "";
        String priority = "none";
        Object priorityRaw = JSONObject.NULL;
        long due;
        long completed;
        boolean isCompleted;
        String notes = "";
        long listId = -1L;
        String listName = "";
        long deleted;
    }

    private static final class EnsureListResult {
        final long id;
        final boolean created;

        EnsureListResult(long id, boolean created) {
            this.id = id;
            this.created = created;
        }
    }

    private static final class QueryResult {
        boolean ok;
        String errorCode = "";
        String errorDetail = "";
        String provider = "";
        List<String> listColumns = new ArrayList<>();
        List<String> taskColumns = new ArrayList<>();
        final List<AccountRecord> accounts = new ArrayList<>();
        final List<ListRecord> lists = new ArrayList<>();
        final List<TaskRecord> tasks = new ArrayList<>();
        int deletedCount;
    }
}
