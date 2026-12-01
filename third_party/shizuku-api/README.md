# Pinned Shizuku API dependency

This directory holds the fixed bytes used by the diagnostic probe APK
(`android-control/runtime-probe/`) to talk to a Shizuku service. Upstream
project: `RikkaApps/Shizuku-API`, Maven coordinates `dev.rikka.shizuku:13.1.5`,
MIT licensed (`LICENSE-shizuku-api`). The `androidx.annotation:annotation:1.3.0`
jar is a POM-declared runtime dependency of those AARs, Apache-2.0 licensed
(`LICENSE-apache-2.0`).

The probe build is a plain `aapt2` + `aidl` + `javac` + `d8` + `zipalign` +
`apksigner` pipeline with no Gradle. That has two consequences:

- AAR manifests are **not** merged into the app manifest. The probe manifest
  therefore declares `rikka.shizuku.ShizukuProvider` (literal authority
  `com.mobileuse.vnext.probe.shizuku`), the `moe.shizuku.manager.permission.API_V23`
  permission and the `moe.shizuku.client.V3_SUPPORT` meta-data itself.
- AAR archives are **not** directly consumable. The build script extracts each
  `classes.jar` and passes it both as a `javac` classpath entry and as a `d8`
  program input.

The `aidl` artifact already contains compiled interfaces (`moe.shizuku.server.*`);
only the probe's own user-service AIDL needs `aidl.exe`.

## Artifacts and checksums

`manifest.json` is the single list of pinned files. Each entry records the exact
source URL, byte size, license and SHA-256. `android-control/runtime-probe/build.ps1`
refuses to build when any file is missing or does not match, and it does not use
the network.

| File | Bytes | SHA-256 |
| --- | --- | --- |
| `api-13.1.5.aar` | 24,652 | `4def9bde498ef8626614c2fc5db9af4749c86f16f6c33e3f5658d35e70bab59b` |
| `provider-13.1.5.aar` | 7,056 | `b0f18cd9812464ec171c53cac93a819fe411718a3965c311f01eb4de265381b3` |
| `aidl-13.1.5.aar` | 23,673 | `33fe7191cdd69fcb66d649264f3b0c47acb2f3d6343afc05b98dbbff6f221963` |
| `shared-13.1.5.aar` | 2,614 | `4659642c9339be0a26e9c65bb8648f7ad6d8f4a465f557993ccbc78802381635` |
| `annotation-1.3.0.jar` | 31,705 | `97dc45afefe3a1e421da42b8b6e9f90491477c45fc6178203e3a5e8a05ee8553` |

## Updating

Replacing a pinned file is a deliberate change: update `manifest.json`, the
table above and the consuming build at the same time, and record the reason in
the maintenance record that motivated the update. Do not download a different
version into these paths silently.