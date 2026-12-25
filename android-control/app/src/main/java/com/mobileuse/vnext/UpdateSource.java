package com.mobileuse.vnext;

import android.content.Context;
import android.net.Network;

import java.io.FilterInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.URI;
import java.net.URL;

import javax.net.ssl.HttpsURLConnection;

/** Production transport. No caller-supplied URLs, headers or authentication. */
final class UpdateSource {
    private UpdateSource() {}

    static InputStream open(Context context, Network network, long assetId, UpdateTransfer transfer)
            throws IOException {
        UpdateFailure.require(assetId >= 0);
        boolean metadata = assetId == 0;
        URI next = URI.create(UpdateDownloadLogic.API + (metadata ? "latest" : "assets/" + assetId));
        for (int hops = 0; ; hops++) {
            transfer.check();
            URL url = next.toURL();
            HttpsURLConnection request = (HttpsURLConnection) (network == null
                    ? url.openConnection() : network.openConnection(url));
            boolean handedOff = false;
            try {
                transfer.connect(request);
                request.setInstanceFollowRedirects(false);
                request.setUseCaches(false);
                request.setConnectTimeout(transfer.timeout(5000));
                request.setReadTimeout(transfer.timeout(15000));
                request.setRequestProperty("User-Agent", "Mobile-Use-Updater");
                request.setRequestProperty("Accept", metadata
                        ? "application/vnd.github+json" : "application/octet-stream");
                request.setRequestProperty("Accept-Encoding", "identity");
                int status = request.getResponseCode();
                transfer.check();
                if (!metadata && (status == 301 || status == 302 || status == 303
                        || status == 307 || status == 308)) {
                    next = UpdateDownloadLogic.redirect(request.getHeaderField("Location"), hops + 1);
                    if ("api.github.com".equals(next.getHost())) {
                        UpdateFailure.require(next.getRawPath().equals(
                                URI.create(UpdateDownloadLogic.API + "assets/" + assetId).getRawPath()));
                    }
                    continue;
                }
                if (status == 429 || status == 403) throw new UpdateFailure("limit");
                if (status == 404 || status == 410) throw new UpdateFailure("metadata");
                if (status != 200) throw new UpdateFailure("network");
                String encoding = request.getContentEncoding();
                UpdateFailure.require(encoding == null || "identity".equalsIgnoreCase(encoding));
                InputStream result = new FilterInputStream(request.getInputStream()) {
                    @Override public void close() throws IOException {
                        try { super.close(); } finally { request.disconnect(); }
                    }
                };
                handedOff = true;
                return result;
            } finally {
                if (!handedOff) request.disconnect();
            }
        }
    }
}
