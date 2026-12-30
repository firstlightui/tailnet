<?php

namespace FirstlightUI\Tailnet\Facades;

use Illuminate\Support\Facades\Facade;

/**
 * @method static array start(?string $authKey = null, string $hostName = 'nativephp-app')
 * @method static array restart()
 * @method static array status()
 * @method static bool openLogin()
 * @method static void signOut()
 * @method static string|null proxyUrl()
 *
 * @see \FirstlightUI\Tailnet\Tailnet
 */
class Tailnet extends Facade
{
    protected static function getFacadeAccessor(): string
    {
        return \FirstlightUI\Tailnet\Tailnet::class;
    }
}
