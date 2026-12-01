<?php

namespace Illuminate\Database;

class Connection implements ConnectionInterface
{
    public function select($query, $bindings = [])
    {
        return [];
    }

    public function getDriverName()
    {
        return 'sqlite';
    }
}
