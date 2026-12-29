<?php

namespace FirstlightUI\Tailnet;

use Illuminate\Support\ServiceProvider;

class TailnetServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton(Tailnet::class);

        if ($this->app->runningInConsole()) {
            $this->commands([Commands\BuildAndroid::class]);
        }
    }
}
