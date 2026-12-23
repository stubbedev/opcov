<?php

namespace App;

use Illuminate\Support\Collection;

final class Filler
{
    /**
     * @param Collection<int, CleanType> $types
     */
    public function __construct(private Collection $types)
    {
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function fill(array $map, string $key): void
    {
        $this->types->push($map[$key]);
    }
}
