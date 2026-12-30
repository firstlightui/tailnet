<?php

namespace FirstlightUI\Tailnet\Commands;

use Illuminate\Support\Facades\Http;
use Native\Mobile\Plugins\Commands\NativePluginHookCommand;

final class BuildAndroid extends NativePluginHookCommand
{
    protected $signature = 'nativephp:tailnet:build-android';

    protected $description = 'Install the verified Tailnet library for Android';

    private const URL = 'https://github.com/firstlightui/tailnet/releases/download/v1.0.0-beta4/libfirstlight_tailnet.so';

    private const SHA256 = '30f21713e96431a73552264757895fcf989ec6351db4d1f991bec79b9abe4977';

    public function handle(): int
    {
        if (! $this->isAndroid()) {
            return self::SUCCESS;
        }

        $main = $this->buildPath().'/app/src/main';
        if ($this->buildPath() === '' || ! is_dir($main)) {
            $this->error('Run this hook through NativePHP with the Android project path.');

            return self::FAILURE;
        }

        $dir = $main.'/jniLibs/arm64-v8a';
        $library = $dir.'/libfirstlight_tailnet.so';
        if (is_file($library) && hash_file('sha256', $library) === self::SHA256) {
            return self::SUCCESS;
        }

        $this->ensureDirectory($dir);
        $download = tempnam($dir, 'tailnet-');
        if ($download === false) {
            return self::FAILURE;
        }

        try {
            $this->info('Downloading '.self::URL);
            $response = Http::timeout(300)->sink($download)->get(self::URL);
            if (! $response->ok() || hash_file('sha256', $download) !== self::SHA256) {
                $this->error('Tailnet download failed verification (HTTP '.$response->status().'). Check the release asset and its SHA-256 checksum.');

                return self::FAILURE;
            }

            return rename($download, $library) ? self::SUCCESS : self::FAILURE;
        } finally {
            if (is_file($download)) {
                unlink($download);
            }
        }
    }
}
