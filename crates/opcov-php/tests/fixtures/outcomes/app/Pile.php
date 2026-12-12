<?php

namespace App;

use Illuminate\Support\Collection;

/**
 * @extends Collection<int, CleanType>
 */
final class Pile extends Collection
{
    public function walked(): void
    {
        $this->each(fn ($type) => $type?->value);
    }

    public function iterated(): void
    {
        foreach ($this as $type) {
            echo $type?->value;
        }
    }

    public function itemized(): void
    {
        foreach ($this->items as $type) {
            echo $type?->value;
        }
    }
}
