<?php

namespace Illuminate\Contracts\Auth;

interface Authenticatable
{
    /**
     * @return string
     */
    public function getAuthIdentifierName();
}
