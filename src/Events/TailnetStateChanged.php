<?php

namespace FirstlightUI\Tailnet\Events;

use Illuminate\Foundation\Events\Dispatchable;
use Native\Mobile\Events\Contracts\DispatchableFromNative;

class TailnetStateChanged implements DispatchableFromNative
{
    use Dispatchable;

    public function __construct(
        public string $state,
        public ?string $ip4 = null,
        public ?string $error = null,
        public ?string $authUrl = null,
    ) {}
}
