<?php

use FirstlightUI\Tailnet\Events\TailnetStateChanged;
use FirstlightUI\Tailnet\Tailnet;
use Native\Mobile\Events\Contracts\DispatchableFromNative;
use Native\Mobile\Testing\FakeBridge;
use Native\Mobile\Testing\Native;

require_once __DIR__.'/../vendor/nativephp/mobile/src/jump_bridge_functions.php';

afterEach(fn () => FakeBridge::disable());

it('joins once, resumes without a key and signs out through the native bridge', function () {
    $bridge = Native::fakeBridge()->respondTo('Tailnet.Start', ['state' => 'starting']);
    $node = new Tailnet;

    expect($node->start('one-use', hostName: 'mobile-client'))->toBe(['state' => 'starting']);
    $node->start();
    $node->signOut();

    $bridge->assertCalled('Tailnet.Start', fn ($p) => $p === ['authKey' => 'one-use', 'hostName' => 'mobile-client'])
        ->assertCalled('Tailnet.Start', fn ($p) => $p === ['authKey' => null, 'hostName' => 'nativephp-app'])
        ->assertCalled('Tailnet.SignOut');
});

it('exposes a login link for QR rendering and requests the browser without replaying the URL', function () {
    $login = ['state' => 'needs_login', 'authUrl' => 'https://login.tailscale.com/a/fixture'];
    $bridge = Native::fakeBridge()->respondTo('Tailnet.Status', $login)
        ->respondTo('Tailnet.OpenLogin', ['opened' => true]);
    $node = new Tailnet;
    expect($node->status())->toBe($login)
        ->and(new TailnetStateChanged(...$login))->toBeInstanceOf(DispatchableFromNative::class)
        ->and((new TailnetStateChanged(...$login))->authUrl)->toBe($login['authUrl'])
        ->and($node->openLogin())->toBeTrue()
        ->and($node->proxyUrl())->toBeNull();
    $bridge->assertCalled('Tailnet.OpenLogin', fn ($params) => $params === []);

    $bridge->respondTo('Tailnet.Status', ['state' => 'needs_machine_auth'])
        ->respondTo('Tailnet.OpenLogin', ['opened' => false]);
    expect($node->status())->toBe(['state' => 'needs_machine_auth'])
        ->and($node->openLogin())->toBeFalse()
        ->and($node->proxyUrl())->toBeNull();
});

it('uses proxy DNS and reads fresh credentials for each request', function () {
    $running = ['state' => 'running', 'proxyHost' => '127.0.0.1', 'proxyPort' => 47123, 'proxyCredential' => 'a/b+@='];
    $bridge = Native::fakeBridge()->respondTo('Tailnet.Status', $running);
    $node = new Tailnet;

    expect($node->proxyUrl())->toBe('socks5h://tsnet:a%2Fb%2B%40%3D@127.0.0.1:47123');
    $bridge->respondTo('Tailnet.Restart', ['state' => 'starting']);
    expect($node->restart())->toBe(['state' => 'starting']);
    $bridge->assertCalled('Tailnet.Restart', fn ($params) => $params === []);
    $bridge->respondTo('Tailnet.Status', ['state' => 'starting']);
    expect($node->proxyUrl())->toBeNull();
    $bridge->respondTo('Tailnet.Status', ['proxyHost' => '::1', 'proxyCredential' => 'new'] + $running);
    $event = new TailnetStateChanged(...$node->status());
    expect($event->proxyHost)->toBe('::1')->and($event->proxyPort)->toBe(47123)->and($event->proxyCredential)->toBe('new');
    expect($node->proxyUrl())->toBe('socks5h://tsnet:new@[::1]:47123');
    $bridge->respondTo('Tailnet.Status', ['state' => 'stopped']);
    expect($node->proxyUrl())->toBeNull();
});

it('does not return an unusable or remote proxy', function (array $changes) {
    Native::fakeBridge()->respondTo('Tailnet.Status', $changes + [
        'state' => 'running', 'proxyHost' => '127.0.0.1', 'proxyPort' => 3128, 'proxyCredential' => 'secret',
    ]);

    expect((new Tailnet)->proxyUrl())->toBeNull();
})->with([
    [['state' => 'starting']],
    [['state' => 'error']],
    [['proxyHost' => 'example.org']],
    [['proxyPort' => 0]],
    [['proxyPort' => 65536]],
    [['proxyCredential' => null]],
]);
