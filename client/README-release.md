# Client releases

Tag a version as `vX.Y.Z` to build the Windows x64 portable ZIP and signed Android APK. GitHub Actions publishes both files on the matching GitHub Release. The Windows ZIP contains the Flutter runner and bundled runtime files; extract it and start `dianhui.exe`.

## Android signing (one-time repository setup)

Create a long-lived upload/release key in a trusted environment and keep a protected backup. Do not commit the keystore or `key.properties`. Add these repository Actions secrets under **Settings → Secrets and variables → Actions**:

- `ANDROID_KEYSTORE_BASE64`: base64 encoding of the JKS/PKCS12 keystore file
- `ANDROID_KEY_ALIAS`: alias created in the keystore
- `ANDROID_KEY_PASSWORD`: key password
- `ANDROID_STORE_PASSWORD`: keystore password

Example encoding command: `base64 -w 0 dianhui-release.jks` (Linux/macOS) or `[Convert]::ToBase64String([IO.File]::ReadAllBytes('dianhui-release.jks'))` (PowerShell). Back up the keystore and passwords securely. Losing the signing key prevents updating the same Android application identity.

For a local release build, place `key.properties` in `client/android/` with `storeFile`, `storePassword`, `keyAlias`, and `keyPassword`. That file and keystore are ignored by Git.

