<?php

namespace App\Http;

use Illuminate\Container\Attributes\DB;
use Illuminate\Database\ConnectionInterface;

class Stats
{
    public function __construct(#[DB] private readonly ConnectionInterface $db)
    {
    }

    public function driver(): string
    {
        return $this->db->getDriverName();
    }
}
