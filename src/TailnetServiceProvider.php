<?php

namespace FirstlightUI\Tailnet;

use Illuminate\Support\ServiceProvider;

class TailnetServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton(Tailnet::class);
    }
}
