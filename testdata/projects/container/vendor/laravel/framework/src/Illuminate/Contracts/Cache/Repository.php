<?php

namespace Illuminate\Contracts\Cache;

interface Repository
{
    public function get($key, $default = null): mixed;
}
