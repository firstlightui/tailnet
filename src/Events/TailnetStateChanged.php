<?php

namespace FirstlightUI\Tailnet\Events;

use Illuminate\Foundation\Events\Dispatchable;

class TailnetStateChanged
{
    use Dispatchable;

    public function __construct(
        public string $state,
        public ?string $ip4 = null,
        public ?string $error = null,
    ) {}
}
