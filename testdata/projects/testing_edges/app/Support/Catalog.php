<?php

namespace App\Support;

class Catalog
{
    public function __construct(private Map $map)
    {
    }

    public function find(): mixed
    {
        $this->map->shouldReceive('record');
        return $this->map->get('/orders');
    }
}
