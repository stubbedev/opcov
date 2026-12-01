<?php

namespace App\Exceptions;

use Exception;

class Failed extends Exception
{
    public function report(): bool
    {
        return false;
    }

    public function context(): array
    {
        return [];
    }

    public function render($request)
    {
        return null;
    }
}
