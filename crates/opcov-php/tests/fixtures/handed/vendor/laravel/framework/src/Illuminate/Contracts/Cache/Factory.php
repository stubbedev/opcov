<?php

namespace Illuminate\Contracts\Cache;

interface Factory
{
    /**
     * @param  string|null  $name
     * @return \Illuminate\Contracts\Cache\Repository
     */
    public function store($name = null);
}
