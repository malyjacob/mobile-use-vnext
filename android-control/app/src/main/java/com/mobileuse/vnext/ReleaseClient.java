package com.mobileuse.vnext;

import android.content.Context;

import java.io.IOException;
import java.io.InputStream;

/** Called off the UI and control workers. This path never requests an APK. */
final class ReleaseClient {
    private ReleaseClient() {}

    static UpdateRelease latest(Context context) throws IOException {
        try (UpdateTransfer transfer = new UpdateTransfer(25000)) {
            try {
                UpdateDownloadLogic.Publication publication;
                try (InputStream stream = UpdateSource.open(context, null, 0, transfer)) {
                    publication = new UpdateDownloadLogic.Publication(
                            transfer.metadata(stream, UpdateDownloadLogic.MAX_RELEASE));
                }
                try (InputStream stream = UpdateSource.open(context, null, publication.manifest, transfer)) {
                    UpdateRelease release = publication.bind(
                            transfer.metadata(stream, (int) publication.manifestSize),
                            context.getPackageName(), UpdateBuild.SIGNING_CERT_SHA256);
                    transfer.check();
                    return release;
                }
            } catch (IOException failure) {
                transfer.check();
                throw failure;
            } catch (RuntimeException unavailable) {
                throw new UpdateFailure("metadata");
            }
        }
    }
}
