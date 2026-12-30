# Firstlight Tailnet

Tailnet lets your NativePHP Mobile app reach private servers by Tailscale address or MagicDNS name. Only requests you send through the app's authenticated SOCKS5 proxy use the node. Other apps and normal HTTP requests keep their existing routes.

The node runs in the app process. It needs no separate Tailscale app, system VPN permission or Network Extension entitlement. Both platforms keep the node identity in app storage excluded from backups.

Part of [Firstlight UI](https://firstlightui.dev/plugins). Free and MIT licensed. Requires PHP ^8.4 and `nativephp/mobile` ^4.6.1. The HTTP example needs cURL with SOCKS5 support.

**Beta3 adds browser and QR sign-in alongside auth keys.** Both platforms use prebuilt libraries. You don't need Go to build your app.

## Install

Install the beta from [Packagist](https://packagist.org/packages/firstlightui/tailnet) in your Laravel app. Pin the version so Composer selects the beta on both platforms:

```bash
composer require firstlightui/tailnet:1.0.0-beta4
php artisan native:plugin:register firstlightui/tailnet
```

To test this checkout on either platform instead, put it next to the app as `../tailnet` on branch `main`. From the app directory:

```bash
composer config repositories.tailnet path ../tailnet
composer require firstlightui/tailnet:dev-main
php artisan native:plugin:register firstlightui/tailnet
php artisan native:plugin:validate vendor/firstlightui/tailnet
```

Rebuild the native app after registration. A PHP-only update cannot install the bridge. When the Swift package version changes, save native customisations and run `php artisan native:install ios` to regenerate the Xcode project before rebuilding. Do not use the beta2 framework for interactive login: its default tsnet logger prints sign-in links.

| Platform | Build requirements |
| --- | --- |
| iOS 18.1+ | `php artisan native:run ios`. Swift Package Manager downloads and verifies `TailscaleKit.xcframework.zip` for device and simulator. |
| Android arm64-v8a | `php artisan native:run android`. The library targets API 26. Use the higher minimum required by your app and Mobile. The manifest adds `INTERNET` and `ACCESS_NETWORK_STATE`. |

The first build needs access to [GitHub release assets](https://github.com/firstlightui/tailnet/releases/tag/v1.0.0-beta4). On Android, NativePHP downloads `libfirstlight_tailnet.so` into the generated project's `app/src/main/jniLibs/arm64-v8a` directory. The hook checks the SHA-256 digest before installation and reuse. A failed download or checksum mismatch stops the build.

## Sign in by link or QR

Call `Tailnet::start(hostName: 'mobile-client')` once. It returns immediately and resumes a saved identity if possible. Otherwise wait for `needs_login`. Offer both actions for the **same** `authUrl`:

1. On this phone, call `Tailnet::openLogin()` from a button tap. It asks the system to open the current public Tailscale link directly, without the SOCKS proxy. `true` means a launch was requested, not that sign-in succeeded. If it returns `false`, refresh status. Avoid browser helpers that log their URL arguments.
2. On another phone, scan a locally generated QR and finish sign-in in the browser. Only show it to someone trusted to enrol this app. The account that **completes sign-in** normally [owns the node](https://tailscale.com/docs/concepts/tailscale-identity) and grants it that identity's access. Scanning does not enrol the scanning phone or merely approve someone else's device.

For a local QR, install `composer require endroid/qr-code:^6.4`. Run this during render and display `$qr` as an image data URI only while non-null. `SvgWriter` works in a Blade WebView with SimpleXML and no GD. For a PNG-only image view, substitute `PngWriter` if the embedded PHP runtime has GD with `imagepng()`.

```php
use Endroid\QrCode\QrCode;
use Endroid\QrCode\Writer\SvgWriter;
use FirstlightUI\Tailnet\Facades\Tailnet;

$status = Tailnet::status();
$url = ($status['state'] ?? null) === 'needs_login' ? ($status['authUrl'] ?? null) : null;
$qr = $url ? (new SvgWriter)->write(new QrCode(data: $url, size: 320, margin: 48))->getDataUri() : null;
```

Re-read status on each event and when returning from the browser. Replace the QR if the URL changes. Remove both actions whenever the URL disappears. Never persist, log, trace or upload the URL, QR, full snapshot or event payload. NativePHP can deliver events to page WebViews as well as native listeners. Use trusted app content and no external QR service.

`needs_machine_auth` means wait for an Owner, Admin or IT admin to [approve the device in Machines](https://tailscale.com/docs/features/access-control/device-management/device-approval). No new login is needed. Both human waits are separate from the 90-second connection stall limit. Keep the app active or return to it. Wait for `running` before making private requests. To cancel or change enrolment methods, call `signOut()` first. This deletes any saved local identity.

## Join with an auth key

Obtain a short-lived, single-use auth key at enrolment. A key normally joins as its creator or its assigned tags. Unless pre-approved it can still require device approval. Restrict the device's access with tailnet policy. Never ship a reusable key in the app or its `.env`.

```php
use FirstlightUI\Tailnet\Facades\Tailnet;

// First enrolment. On later launches use Tailnet::start() with the saved identity.
Tailnet::start($authKey, hostName: 'mobile-client');
```

In a later action, read the current URL. **Do not send the request if the URL is null.** Passing null to the client can bypass the proxy. `socks5h` lets the node resolve the name. Replace the example host with your own service.

```php
use FirstlightUI\Tailnet\Facades\Tailnet;
use Illuminate\Support\Facades\Http;

$proxy = Tailnet::proxyUrl();
if ($proxy === null) {
    return;
}

$config = Http::withOptions(['proxy' => $proxy, 'allow_redirects' => false])
    ->timeout(10)
    ->get('https://api.example.ts.net/api/config')
    ->throw()
    ->json();
```

`start()` returns at once. Listen for the state change in a NativeComponent:

```php
use FirstlightUI\Tailnet\Events\TailnetStateChanged;
use Native\Mobile\Attributes\On;

#[On(TailnetStateChanged::class)]
public function tailnetChanged(string $state, ...$details): void
{
    // Re-render from current status, including on a replacement needs_login link.
}
```

| Method | Returns |
| --- | --- |
| `Tailnet::start(?string $authKey = null, string $hostName = 'nativephp-app')` | The current snapshot. Calling again while starting or running does not replace the node. |
| `Tailnet::restart()` | Rebuilds a running or failed node with the same host name and saved identity. Returns `starting` while rebuilding. Leaves stopped, joining and pending login or approval sessions alone. |
| `Tailnet::status()` | `stopped`, `starting`, `needs_login` with `authUrl`, `needs_machine_auth`, `error` with `error`, or `running` with `ip4`, `ip6`, `proxyHost`, `proxyPort` and `proxyCredential`. Without `nativephp_call` the state is `unavailable`. |
| `Tailnet::openLogin()` | Requests the current login link in the browser. Returns `false` when no link is ready. |
| `Tailnet::proxyUrl()` | A `socks5h://` URL for the HTTP client, or `null` when the node isn't running. |
| `Tailnet::signOut()` | Returns void. Stops the node and removes its local identity. This does not revoke the device in the admin console. |

On foreground, a running node returns to `starting` while Tailnet checks the backend and negotiates SOCKS5 on loopback. `proxyUrl()` returns `null` during this check. If either check fails, Tailnet closes the node and rejoins from disk without replaying the enrolment key. Neither platform runs a background service. After process termination call `start()` again.

`TailnetStateChanged` now includes `ip4`, `ip6`, `proxyHost`, `proxyPort` and `proxyCredential` when running. **Treat events as sensitive**, including in WebViews. Keep them out of logs and UI state. Read `proxyUrl()` again for each request. The local checks cannot guarantee that a particular peer is reachable. If requests still fail, call `Tailnet::restart()` once and wait for `running` before retrying a safe request. Only `signOut()` deletes the saved identity.

## Test the checkout

```bash
composer install
composer test
```

To test or rebuild the Android library itself, use Go 1.27.5. Cross-compilation also needs Bash on Linux or macOS and the Android NDK. Set `ANDROID_HOME` to the SDK containing `ndk/27.0.12077973`, or point `ANDROID_NDK_HOME` at the NDK directly.

```bash
go -C android test -race ./...
bash bin/build-android
```

The standalone build writes `build/android/arm64-v8a/libfirstlight_tailnet.so`. The automated tests use simulated bridge responses and nodes. On each device, join with a disposable key, check the running event, fetch a known private response by MagicDNS, relaunch without a key and verify the same identity. Test suspension and network changes, then sign out and confirm that `proxyUrl()` returns null and relaunch requires fresh enrolment.

## Rebuilding TailscaleKit

Build from the repository root with Go 1.27.5 and Xcode 27.3 on macOS. The script clones [libtailscale at 6e39932](https://github.com/tailscale/libtailscale/commit/6e39932) into a fresh `build/libtailscale`, discards both tsnet loggers and compiles out log uploads for device and simulator. It exports a control URL constant so the bridge cannot accidentally compile with an older logging framework.

```bash
bash bin/build-ios
```

For each release, stage both `TailscaleKit.xcframework.zip` and `libfirstlight_tailnet.so`. Before tagging, update the release URLs and SHA-256 digests in `Package.swift` and `src/Commands/BuildAndroid.php`, and both versions in `nativephp.json`. Publish both assets on the matching GitHub release. Keep previous releases intact for apps pinned to them.

## Licences

The plugin is [MIT licensed](LICENSE). Include the BSD 3-Clause notices for [TailscaleKit and libtailscale](LICENSE-TailscaleKit) on iOS and [Tailscale](LICENSE-Tailscale) on Android, along with applicable dependency notices. The app contains WireGuard encryption. Account for it in store export compliance declarations.
