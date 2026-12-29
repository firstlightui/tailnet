<?php

namespace FirstlightUI\Tailnet\Commands;

use Native\Mobile\Plugins\Commands\NativePluginHookCommand;
use Symfony\Component\Process\Process;

final class BuildAndroid extends NativePluginHookCommand
{
    protected $signature = 'nativephp:tailnet:build-android';

    protected $description = 'Build the in-app Tailscale node for Android';

    public function handle(): int
    {
        if (! $this->isAndroid()) {
            return self::SUCCESS;
        }

        if (! is_dir($this->buildPath().'/app/src/main') || ! is_file($this->pluginPath().'/bin/build-android')) {
            $this->error('Run this hook through NativePHP with the Android project and Tailnet source paths.');

            return self::FAILURE;
        }

        $build = new Process(['bash', 'bin/build-android'], $this->pluginPath(), [
            'TAILNET_ANDROID_OUT' => realpath($this->buildPath()).'/app/src/main/jniLibs',
        ]);
        $build->setTimeout(null);

        return $build->run(fn ($type, $output) => $this->output->write($output));
    }
}
