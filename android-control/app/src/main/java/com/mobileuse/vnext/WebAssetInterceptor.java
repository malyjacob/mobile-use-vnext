package com.mobileuse.vnext;

import android.content.res.AssetManager;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebView;
import android.webkit.WebViewClient;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.HashMap;
import java.util.Map;

/** Serves packaged UI assets from the controller's synthetic HTTPS origin. */
final class WebAssetInterceptor extends WebViewClient {
    static final String ENTRY_URL = "https://appassets.local/";
    private static final String HOST = "appassets.local";
    private static final String CSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "
            + "img-src 'self' data:; connect-src 'none'; object-src 'none'; "
            + "frame-ancestors 'none'; base-uri 'none'";
    private static final byte[] EMPTY = new byte[0];

    interface MainFrameError {
        void onError(WebView view, String code);
    }

    interface RendererExit {
        void onExit(WebView view, boolean crashed);
    }

    private final AssetManager assets;
    private final MainFrameError mainFrameError;
    private final RendererExit rendererExit;

    WebAssetInterceptor(AssetManager assets, MainFrameError mainFrameError, RendererExit rendererExit) {
        this.assets = assets;
        this.mainFrameError = mainFrameError;
        this.rendererExit = rendererExit;
    }

    @Override public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
        if (!HOST.equalsIgnoreCase(request.getUrl().getHost())) {
            return null;
        }
        WebAssetPath.Resolved result = WebAssetPath.resolve(request.getMethod(), request.getUrl().toString());
        if (result.status != WebAssetPath.STATUS_OK) {
            return rejected(result.status);
        }
        try {
            InputStream asset = assets.open(result.assetPath, AssetManager.ACCESS_STREAMING);
            // WebResourceResponse takes MIME type and character encoding as separate values.
            int charset = result.mimeType.indexOf(';');
            String mime = charset < 0 ? result.mimeType : result.mimeType.substring(0, charset);
            return new WebResourceResponse(mime, charset < 0 ? null : "UTF-8", 200, "OK",
                    headers(result.cacheControl), asset);
        } catch (IOException missing) {
            return rejected(WebAssetPath.STATUS_NOT_FOUND);
        }
    }

    private static WebResourceResponse rejected(int status) {
        return new WebResourceResponse("text/plain", "UTF-8", status,
                status == WebAssetPath.STATUS_FORBIDDEN ? "Forbidden" : "Not Found",
                headers("no-store"), new ByteArrayInputStream(EMPTY));
    }

    private static Map<String, String> headers(String cacheControl) {
        Map<String, String> headers = new HashMap<>();
        headers.put("Content-Security-Policy", CSP);
        headers.put("X-Content-Type-Options", "nosniff");
        headers.put("Cache-Control", cacheControl);
        return headers;
    }

    @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
        return true;
    }

    @Override public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
        if (request.isForMainFrame()) {
            mainFrameError.onError(view, "asset_error");
        }
    }

    @Override public void onReceivedHttpError(WebView view, WebResourceRequest request, WebResourceResponse error) {
        if (request.isForMainFrame() && error.getStatusCode() >= 400) {
            mainFrameError.onError(view, "http_error");
        }
    }

    @Override public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) {
        rendererExit.onExit(view, detail.didCrash());
        return true;
    }
}
