<?php

namespace App\Exceptions;

use Illuminate\Foundation\Exceptions\Handler as ExceptionHandler;
use Throwable;

class Handler extends ExceptionHandler
{
    public function register()
    {
    }

    public function report(Throwable $e)
    {
    }

    public function render($request, Throwable $e)
    {
        return null;
    }
}
