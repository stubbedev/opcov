<?php

namespace App\Reports;

final class Locator
{
    public static $handler = 'App\Reports\Report';

    public function locate(): string
    {
        return app(static::$handler)->render();
    }
}
