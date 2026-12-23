<?php

namespace App\Services;

use Illuminate\Database\ConnectionInterface;

class FakeConnection implements ConnectionInterface
{
    public function select($query, $bindings = [])
    {
        return [];
    }

    public function getDriverName()
    {
        return 'fake';
    }
}
