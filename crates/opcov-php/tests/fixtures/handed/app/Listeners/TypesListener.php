<?php

namespace App\Listeners;

use App\CleanType;
use Illuminate\Support\Collection;

final class TypesListener
{
    /**
     * @param Collection<int, CleanType> $types
     */
    public function handle(Collection $types): void
    {
        $types->each(fn ($type) => $type?->value);
    }
}
