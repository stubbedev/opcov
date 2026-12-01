<?php

namespace Illuminate\Support\Facades;

class Storage extends Facade
{
    /**
     * @return string
     */
    protected static function getFacadeAccessor()
    {
        return 'filesystem';
    }
}
