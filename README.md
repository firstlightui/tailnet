# Firstlight Tailnet

Tailnet lets your NativePHP Mobile app reach private servers by Tailscale address or MagicDNS name. Only requests you send through the app's authenticated SOCKS5 proxy use the node. Other apps and normal HTTP requests keep their existing routes.

The node runs in the app process. It needs no separate Tailscale app, system VPN permission or Network Extension entitlement. Both platforms keep the node identity in app storage excluded from backups.

Part of [Firstlight UI](https://firstlightui.dev/plugins). Free and MIT licensed. Requires PHP ^8.4 and `nativephp/mobile` ^4.6. The HTTP example needs cURL with SOCKS5 support.

**`v1.0.0-beta2` uses prebuilt libraries on both platforms.** You don't need Go to build your app. A live join and private request on a phone still need verification.

## Install

Install the beta from [Packagist](https://packagist.org/packages/firstlightui/tailnet) in your Laravel app. Pin the version so Composer selects the beta on both platforms:

```bash
composer require firstlightui/tailnet:1.0.0-beta2
php artisan native:plugin:register firstlightui/tailnet
```

To test this checkout on either platform instead, put it next to the app as `../tailnet` on branch `main`. From the app directory:

```bash
composer config repositories.tailnet path ../tailnet
composer require firstlightui/tailnet:dev-main
php artisan native:plugin:register firstlightui/tailnet
php artisan native:plugin:validate vendor/firstlightui/tailnet
```

Rebuild the native app after registration. A PHP-only update cannot install the bridge. If upgrading from beta1, check that Xcode resolves the Tailnet package at `1.0.0-beta2` or later. If the generated project still references `0.1.0`, regenerate it after saving any native customisations.

| Platform | Build requirements |
| --- | --- |
| iOS 18.1+ | `php artisan native:run ios`. Swift Package Manager downloads and verifies `TailscaleKit.xcframework.zip` for device and simulator. |
| Android arm64-v8a | `php artisan native:run android`. The library targets API 26. Use the higher minimum required by your app and Mobile. The manifest adds `INTERNET` and `ACCESS_NETWORK_STATE`. |

The first build needs access to [GitHub release assets](https://github.com/firstlightui/tailnet/releases/tag/v1.0.0-beta2). On Android, NativePHP downloads `libfirstlight_tailnet.so` into the generated project's `app/src/main/jniLibs/arm64-v8a` directory. The hook checks the SHA-256 digest before installation and reuse. A failed download or checksum mismatch stops the build.

## Use

Obtain a short-lived, single-use auth key at enrolment. Restrict the device's access with tailnet policy. Never ship a reusable key in the app or its `.env`. There is no interactive login.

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
public function tailnetChanged(string $state, ?string $ip4 = null, ?string $error = null): void
{
    // $state is starting, running, stopped or error
}
```

| Method | Returns |
| --- | --- |
| `Tailnet::start(?string $authKey = null, string $hostName = 'nativephp-app')` | The current snapshot. Calling again while starting or running does not replace the node. |
| `Tailnet::status()` | `state`, plus `error` on failure or `ip4`, `ip6`, `proxyHost`, `proxyPort` and `proxyCredential` when running. Without `nativephp_call` the state is `unavailable`. |
| `Tailnet::proxyUrl()` | A `socks5h://` URL for the HTTP client, or `null` when the node isn't running. |
| `Tailnet::signOut()` | Returns void. Stops the node and removes its local identity. Enrol again with a fresh key. This does not revoke the device in the admin console. |

Keep the status and proxy URL out of logs and UI state. The event carries only `state` and optional `ip4` or `error`. Android times out a join after 90 seconds. Neither platform runs a background service. After suspension, check status and handle connection failures: iOS can reclaim the loopback socket even if the snapshot still says `running`. Restart the app if needed.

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

The binary comes from [tailscale/libtailscale](https://github.com/tailscale/libtailscale) at [`6e39932`](https://github.com/tailscale/libtailscale/commit/6e39932), built with Go 1.27.3 and Xcode 27.3 for device and simulator. To build a new one:

```bash
git clone https://github.com/tailscale/libtailscale && cd libtailscale/swift
make ios-fat
cd build/Build/Products/Release-iphonefat
ditto -c -k --sequesterRsrc --keepParent TailscaleKit.xcframework TailscaleKit.xcframework.zip
swift package compute-checksum TailscaleKit.xcframework.zip
```

For each release, stage both `TailscaleKit.xcframework.zip` and `libfirstlight_tailnet.so`. Before tagging, update the release URLs and SHA-256 digests in `Package.swift` and `src/Commands/BuildAndroid.php`, and both versions in `nativephp.json`. Publish both assets on the matching GitHub release. Keep previous releases intact for apps pinned to them.

## Licences

The plugin is [MIT licensed](LICENSE). Include the BSD 3-Clause notices for [TailscaleKit and libtailscale](LICENSE-TailscaleKit) on iOS and [Tailscale](LICENSE-Tailscale) on Android, along with applicable dependency notices. The app contains WireGuard encryption. Account for it in store export compliance declarations.
