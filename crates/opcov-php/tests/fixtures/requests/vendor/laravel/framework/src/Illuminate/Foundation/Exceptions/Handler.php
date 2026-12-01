<?php

namespace Illuminate\Foundation\Exceptions;

use Illuminate\Contracts\Debug\ExceptionHandler;
use Throwable;

class Handler implements ExceptionHandler
{
    public function register()
    {
    }

    public function report(Throwable $e)
    {
    }

    public function shouldReport(Throwable $e)
    {
        return true;
    }

    protected function context()
    {
        return [];
    }

    public function render($request, Throwable $e)
    {
        return null;
    }

    protected function prepareException(Throwable $e)
    {
        return $e;
    }

    public function renderForConsole($output, Throwable $e)
    {
    }
}
