<?php

namespace Illuminate\Http;

class Request
{
    /**
     * @var \Closure
     */
    protected $userResolver;

    /**
     * Get the user making the request.
     *
     * @param  string|null  $guard
     * @return mixed
     */
    public function user($guard = null)
    {
        return call_user_func($this->userResolver, $guard);
    }
}
