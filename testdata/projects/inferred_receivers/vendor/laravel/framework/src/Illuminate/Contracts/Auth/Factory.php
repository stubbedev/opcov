<?php

namespace Illuminate\Contracts\Auth;

interface Factory
{
    /**
     * @param  string|null  $name
     * @return \Illuminate\Contracts\Auth\Guard|\Illuminate\Contracts\Auth\StatefulGuard
     */
    public function guard($name = null);

    /**
     * @param  string  $name
     * @return void
     */
    public function shouldUse($name);
}
