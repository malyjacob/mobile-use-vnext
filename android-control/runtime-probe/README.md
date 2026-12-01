# Runtime probe APK

Diagnostic-only Android app (`com.mobileuse.vnext.probe`) for the Shizuku
self-deploy route. It is **not** a release artifact: it never enters
`build/release`, never changes `release/versions.json` and is uninstalled after
verification. Its results decide how phase 04 carries the Go ↔ App local IPC
and how phase 07 packages Go binaries.

What one run measures:

- whether the app can execute the two real Go binaries extracted from
  `lib/arm64-v8a/` under its own UID;
- whether `device-service` starts with an isolated private state directory,
  serves `/health`, reports `can_start=false` and loses the second instance to
  the directory lock with exit code 3;
- whether `device-mcp -transport http` rejects an unauthenticated request with
  401 and completes the legacy `initialize` handshake with the authenticated
  bearer token;
- whether a filesystem `AF_UNIX` socket in `files/` (mode `0600`) works
  same-UID in `SELinux=Enforcing` (Go listens, the app connects, both sides read
  `SO_PEERCRED`);
- whether an authorized Shizuku user service runs as UID 2000 with exact
  `Process.waitFor()` exit codes and can stream a real screenshot plus a fixed
  2 MiB sample through `ParcelFileDescriptor` pipes;
- whether both Go processes stop from the app and free their ports.

## Build

Prerequisites: JDK 17, Android SDK platform `android-37.0` (for `android.jar`
and `framework.aidl`), build-tools `36.0.0`, Go 1.27 with
`GOEXPERIMENT=jsonv2`. The pinned Shizuku AARs are committed under
`third_party/shizuku-api/13.1.5/`; the build refuses bytes that do not match
`third_party/shizuku-api/13.1.5/manifest.json` and it does not use the network.

```powershell
pwsh -File android-control/runtime-probe/build.ps1
```

Outputs (gitignored, under `android-control/build-probe/`):

- `native/*`: `device-service`, `device-mcp` and `unixprobe` built from the
  current sources with `scripts/build.ps1` (which is used unchanged);
- `probe.apk`: `versionCode=1`, `versionName=<release>-probe`, non-debuggable,
  `extractNativeLibs=true`, three STORED `lib/arm64-v8a/*.so` entries,
  `zipalign -P 16` aligned and signed with the probe-only keystore in
  `build-probe/signing/`;
- the script prints each ELF SHA-256 and the APK SHA-256, and asserts the APK
  entries, badging, alignment and the self-written manifest items
  (`ShizukuProvider` authority, `API_V23`, `V3_SUPPORT`).

## Host JVM tests

```powershell
pwsh -File android-control/runtime-probe/test.ps1
```

These compile only the pure-Java stream boundary (`BoundedStreamReader`,
`StreamVerdict`, `ProbeSample`) with `javac --release 8` and run two fixture
mains. No Android SDK, adb or device is involved. The reverse control for the
completeness check is documented in the phase-03 verification record.

## Device protocol

One scripted run does the install, the permission interaction and the result
collection without manual tapping:

```powershell
# first run: deny the Shizuku permission request, all non-Shizuku checks still run
pwsh -File android-control/runtime-probe/run.ps1 -Permission deny
# second run: allow it, then uninstall and drop the forward
pwsh -File android-control/runtime-probe/run.ps1 -Permission allow -NoInstall -Uninstall
```

`run.ps1` starts `adb install` in the background and answers the ColorOS
install interception (`继续安装`) when it appears, launches the probe, forwards
`19884`, polls until `probe.done`, and taps the Shizuku dialog once it is on
screen (`始终允许` for `allow`, `拒绝` for `deny`). UI targets are located through
`uiautomator dump` text and bounds; a missing expected button is reported, never
guessed by coordinates. Each run writes `run-<n>-<permission>.json` and a
`-host.txt` with process/port/native-directory checks under the gitignored
`android-control/build-probe/runs/`.

Observed device behaviour that the script handles:

- a first fresh install is intercepted by the ColorOS package-detail page
  (`com.oplus.appdetail`, buttons `继续安装` / `取消安装`) after a short
  "正在准备…" wait; reloading the same signature later can install silently;
- launching the probe raises Shizuku's `RequestPermissionActivity` with
  `始终允许` / `拒绝`; the permission dialog belongs to Shizuku, not the probe.

The manual alternative is still available:

```text
adb install -r android-control/build-probe/probe.apk
adb shell monkey -p com.mobileuse.vnext.probe -c android.intent.category.LAUNCHER 1
adb forward tcp:19884 tcp:19884
# poll until probe.done is true, then read the JSON
curl http://127.0.0.1:19884/probe-result
```

Between manual runs the host `am force-stop`s the app so the process, the result
page on `19884` and the private run directory are recreated cleanly:

```text
adb shell am force-stop com.mobileuse.vnext.probe
```

The result page listens on `127.0.0.1:19884` only, answers `GET /probe-result`
and `GET /probe-health` with `Cache-Control: no-store` and never returns tokens,
screenshot bytes, tree text or command output. `device-service` uses
`127.0.0.1:19880`, `device-mcp` uses `127.0.0.1:19882`; both are checked free at
run start and closed at run end.

After the second run the host removes the forward and uninstalls the app:

```text
adb forward --remove tcp:19884
adb uninstall com.mobileuse.vnext.probe
```

## Dependencies

`third_party/shizuku-api/13.1.5/` carries the four `dev.rikka.shizuku:13.1.5`
AARs and `androidx.annotation:annotation:1.3.0` with source URLs, sizes,
SHA-256 and licenses. AAR manifests are not merged by this plain `aapt2` build,
so the probe manifest declares the Shizuku provider, its literal authority and
the `API_V23`/`V3_SUPPORT` entries itself. The `aidl` AAR ships compiled
interfaces; only `IProbeUserService.aidl` is generated here.