<?php

namespace Illuminate\Auth\Access;

class Gate
{
    /**
     * @param  \UnitEnum|string  $ability
     * @param  callable|array|string  $callback
     * @return $this
     */
    public function define($ability, $callback)
    {
        return $this;
    }
}
