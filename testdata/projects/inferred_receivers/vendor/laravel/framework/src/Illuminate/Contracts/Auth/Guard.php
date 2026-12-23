<?php

namespace Illuminate\Contracts\Auth;

interface Guard
{
    /**
     * @return bool
     */
    public function check();

    /**
     * @return \Illuminate\Contracts\Auth\Authenticatable|null
     */
    public function user();
}
