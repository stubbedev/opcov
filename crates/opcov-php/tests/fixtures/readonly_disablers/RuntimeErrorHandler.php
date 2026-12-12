<?php

namespace App\Disablers;

final class RuntimeErrorHandler
{
    public function install(string $handler): void
    {
        set_error_handler($handler);
    }
}
