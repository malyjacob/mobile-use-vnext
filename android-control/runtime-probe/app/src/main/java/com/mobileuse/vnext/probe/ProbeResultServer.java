package com.mobileuse.vnext.probe;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;

/**
 * Read-only result page on 127.0.0.1:19884. It answers {@code GET /probe-result}
 * with the current report JSON and {@code GET /probe-health} with a tiny liveness
 * object. The listener lives for the whole app process (one instance per
 * process), so a run's result stays readable after the run's own children stop.
 */
final class ProbeResultServer implements Runnable {

    private static final int PORT = 19884;
    private static final int MAX_HEADER_BYTES = 8 * 1024;

    private static volatile ProbeResultServer instance;

    private final ServerSocket server;

    private ProbeResultServer(ServerSocket server) {
        this.server = server;
    }

    /** Starts the page once per process; a bind failure is recorded, never fatal. */
    static synchronized void ensureStarted(ProbeReport report) {
        if (instance != null) {
            return;
        }
        try {
            ServerSocket socket = new ServerSocket();
            socket.bind(new InetSocketAddress(InetAddress.getByName("127.0.0.1"), PORT), 4);
            instance = new ProbeResultServer(socket);
            Thread thread = new Thread(instance, "probe-result-server");
            thread.setDaemon(true);
            thread.start();
            report.step("result_server", "ok", "port=" + PORT);
        } catch (IOException e) {
            report.step("result_server", "failed", e.getClass().getSimpleName());
        }
    }

    @Override
    public void run() {
        while (!server.isClosed()) {
            Socket client;
            try {
                client = server.accept();
            } catch (IOException e) {
                return;
            }
            try {
                serve(client);
            } catch (IOException ignored) {
                // A single malformed or aborted request never stops the page.
            } finally {
                try {
                    client.close();
                } catch (IOException ignored) {
                    // Nothing else to release.
                }
            }
        }
    }

    private void serve(Socket client) throws IOException {
        client.setSoTimeout(5000);
        BufferedReader reader = new BufferedReader(new InputStreamReader(client.getInputStream(), "UTF-8"));
        String requestLine = reader.readLine();
        if (requestLine == null) {
            return;
        }
        int consumed = requestLine.length();
        String header;
        while ((header = reader.readLine()) != null && !header.isEmpty()) {
            consumed += header.length();
            if (consumed > MAX_HEADER_BYTES) {
                write(client, 431, "text/plain", "request header too large");
                return;
            }
        }
        String[] parts = requestLine.split(" ");
        String method = parts.length > 0 ? parts[0] : "";
        String path = parts.length > 1 ? parts[1] : "";
        if (!"GET".equals(method)) {
            write(client, 405, "text/plain", "method not allowed");
            return;
        }
        if ("/probe-result".equals(path)) {
            ProbeReport report = ProbeActivity.latest;
            write(client, 200, "application/json; charset=utf-8",
                    report == null ? "{\"probe\":{\"done\":false}}" : report.json());
            return;
        }
        if ("/probe-health".equals(path)) {
            ProbeReport report = ProbeActivity.latest;
            boolean done = report != null && report.done();
            write(client, 200, "application/json; charset=utf-8",
                    "{\"ok\":true,\"done\":" + done + "}");
            return;
        }
        write(client, 404, "text/plain", "not found");
    }

    private static void write(Socket client, int status, String contentType, String body) throws IOException {
        byte[] bytes = body.getBytes("UTF-8");
        String reason = status == 200 ? "OK" : status == 404 ? "Not Found" : status == 431 ? "Request Header Fields Too Large" : "Method Not Allowed";
        String head = "HTTP/1.1 " + status + " " + reason + "\r\n"
                + "Content-Type: " + contentType + "\r\n"
                + "Cache-Control: no-store\r\n"
                + "Content-Length: " + bytes.length + "\r\n"
                + "Connection: close\r\n\r\n";
        OutputStream out = client.getOutputStream();
        out.write(head.getBytes("UTF-8"));
        out.write(bytes);
        out.flush();
    }
}