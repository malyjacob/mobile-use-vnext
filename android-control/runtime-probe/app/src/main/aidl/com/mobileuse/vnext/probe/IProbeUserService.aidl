package com.mobileuse.vnext.probe;

import android.os.ParcelFileDescriptor;

/**
 * Probe-only user-service interface. The reserved destroy transaction is the
 * Shizuku convention: the server calls {@code FIRST_CALL_TRANSACTION + 16777114},
 * which is transaction 16777115.
 */
interface IProbeUserService {

    void destroy() = 16777114;

    int pid() = 1;

    int uid() = 2;

    String identity() = 3;

    int exitCode(String command) = 4;

    String streamSample(in ParcelFileDescriptor sink, int mode) = 5;

    String streamScreenshot(in ParcelFileDescriptor sink) = 6;
}