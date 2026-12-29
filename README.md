# Firstlight Tailnet

Tailnet runs a Tailscale node inside your NativePHP Mobile app, so PHP can reach machines on your tailnet, such as a home server, with no VPN.

- **No VPN, no extra app:** the node runs in the app's own process with Tailscale's [TailscaleKit](https://github.com/tailscale/libtailscale/tree/main/swift). There's no "Allow VPN" prompt or Network Extension entitlement, and it works alongside any VPN already on the phone.
- **Plain Laravel HTTP:** the node serves a SOCKS5 proxy on loopback. Pass `Tailnet::proxyUrl()` to Laravel's HTTP client and requests reach tailnet addresses and MagicDNS names.
- **Joins once:** the app joins with an auth key the first time and keeps its device identity in app storage, excluded from backups.

Free and MIT licensed. Composer package `firstlightui/tailnet`, PHP namespace `FirstlightUI\Tailnet`. Requires PHP 8.4 or later, `nativephp/mobile` ^4.6 and iOS 18.1 or later.

**Early release.** It builds and runs on the iOS 27 simulator and a physical iPhone, and reaches Tailscale's control server. Joining a tailnet end to end on a phone hasn't been tested yet.

## What this does not do

- **Android.** Not yet; Tailnet calls return `unavailable` there.
- **Recover after suspension.** iOS can reclaim the loopback proxy while the app is in the background. Check `Tailnet::status()` when the app resumes and call `start()` again if requests fail.
- **Run in the background.** The node runs while the app does.
- **Interactive login.** Tailnet joins with an auth key. Tagged, pre-approved, single-use keys suit apps handed to other people.

## Install

```bash
composer require firstlightui/tailnet
php artisan native:plugin:register firstlightui/tailnet
```

There's nothing to add to Xcode. This repository is also a Swift package, and on every build NativePHP adds it to the app, which downloads the prebuilt TailscaleKit binary from this repository's release, about 26 MB.

## Use

```php
use FirstlightUI\Tailnet\Facades\Tailnet;
use Illuminate\Support\Facades\Http;

Tailnet::start($authKey, hostName: 'family-phone-colleen'); // returns at once

// Once Tailnet::status()['state'] is 'running':
$config = Http::withOptions(['proxy' => Tailnet::proxyUrl()])
    ->get('http://100.95.107.93:8123/api/config')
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
| `Tailnet::start(?string $authKey, string $hostName)` | The current status. The auth key is only needed the first time. |
| `Tailnet::status()` | `state`, and when running `ip4`, `ip6`, `proxyHost`, `proxyPort` and `proxyCredential`. |
| `Tailnet::proxyUrl()` | A `socks5h://` URL for the HTTP client, or `null` when the node isn't running. |
| `Tailnet::signOut()` | Stops the node and deletes its identity, so the next start needs a new key. |

## Rebuilding TailscaleKit

The binary comes from [tailscale/libtailscale](https://github.com/tailscale/libtailscale) at [`6e39932`](https://github.com/tailscale/libtailscale/commit/6e39932), built with Go 1.27.3 and Xcode 27.3 for device and simulator. To build a new one:

```bash
git clone https://github.com/tailscale/libtailscale && cd libtailscale/swift
make ios-fat
cd build/Build/Products/Release-iphonefat
ditto -c -k --sequesterRsrc --keepParent TailscaleKit.xcframework TailscaleKit.xcframework.zip
swift package compute-checksum TailscaleKit.xcframework.zip
```

Attach the zip to a new release, then update the URL and checksum in `Package.swift` and the version in `nativephp.json`.

## Licences

The plugin is MIT licensed ([LICENSE](LICENSE)). TailscaleKit and libtailscale are Copyright (c) Tailscale Inc & AUTHORS under the BSD 3-Clause licence ([LICENSE-TailscaleKit](LICENSE-TailscaleKit)); apps that ship them must include that notice. The app then contains encryption (WireGuard), so answer App Store Connect's export compliance question accordingly.
