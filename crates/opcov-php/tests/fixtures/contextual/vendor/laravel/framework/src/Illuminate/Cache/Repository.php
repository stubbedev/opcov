<?php

namespace Illuminate\Cache;

use Illuminate\Contracts\Cache\Repository as CacheContract;

class Repository implements CacheContract
{
    public function get($key, $default = null): mixed
    {
        return $default;
    }
}
