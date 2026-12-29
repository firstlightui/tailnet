<?php

use FirstlightUI\Tailnet\Commands\BuildAndroid;
use Illuminate\Container\Container;
use Illuminate\Filesystem\Filesystem;
use Illuminate\Foundation\Application;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\Facades\Http;
use Symfony\Component\Console\Tester\CommandTester;

it('rejects stale and corrupt Android libraries without installing unverified bytes', function () {
    $root = sys_get_temp_dir().'/tailnet-'.bin2hex(random_bytes(8));
    $dir = $root.'/app/src/main/jniLibs/arm64-v8a';
    $library = $dir.'/libfirstlight_tailnet.so';
    $container = Container::getInstance();

    try {
        mkdir($dir, 0755, true);
        file_put_contents($library, 'stale');
        $command = new BuildAndroid;
        $command->setLaravel(new Application);
        Http::swap(new Factory);
        Http::fake(fn () => Http::response('corrupt', 200));

        $tester = new CommandTester($command);
        expect($tester->execute(['--platform' => 'android', '--build-path' => $root]))->toBe(1)
            ->and(file_get_contents($library))->toBe('stale')
            ->and(glob($dir.'/*'))->toBe([$library]);
        $manifest = json_decode(file_get_contents(__DIR__.'/../nativephp.json'), true);
        Http::assertSent(fn ($request) => $request->url() === 'https://github.com/firstlightui/tailnet/releases/download/v'.$manifest['version'].'/libfirstlight_tailnet.so');
    } finally {
        Http::clearResolvedInstance(Factory::class);
        Container::setInstance($container);
        (new Filesystem)->deleteDirectory($root);
    }
});
