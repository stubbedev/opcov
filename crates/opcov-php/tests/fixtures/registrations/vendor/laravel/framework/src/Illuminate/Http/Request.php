<?php

namespace Illuminate\Http;

use Illuminate\Support\Traits\Macroable;

class Request
{
    use Macroable;

    /**
     * @return string
     */
    public function path()
    {
        return '/';
    }
}
