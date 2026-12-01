<?php

namespace Illuminate\Database\Eloquent;

abstract class Model
{
    /**
     * @var array<string, string>
     */
    protected $casts = [];

    /**
     * @param  string  $key
     * @return mixed
     */
    public function __get($key)
    {
        return null;
    }
}
