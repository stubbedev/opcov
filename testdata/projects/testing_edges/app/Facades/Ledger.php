<?php

namespace App\Facades;

use Illuminate\Support\Facades\Facade;

class Ledger extends Facade
{
    protected static function getFacadeAccessor()
    {
        return \App\Services\Ledger::class;
    }
}
