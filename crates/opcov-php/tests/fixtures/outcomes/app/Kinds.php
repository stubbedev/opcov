<?php

namespace App;

use Illuminate\Support\Collection;

/**
 * @extends Collection<int, CleanType>
 */
final class Kinds extends Collection
{
    /**
     * @param array<string, CleanType> $map
     */
    public function pushed(array $map, string $key): void
    {
        $this->push($map[$key]);
        $this->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function pushedToParent(array $map, string $key): void
    {
        parent::push($map[$key]);
        $this->each(fn ($type) => $type?->value);
    }
}
