<?php

namespace Illuminate\Foundation\Configuration;

class Exceptions
{
    public function report(callable $using)
    {
        return $this;
    }
}
