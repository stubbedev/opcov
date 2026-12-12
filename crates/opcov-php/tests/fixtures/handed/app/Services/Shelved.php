<?php

namespace App\Services;

use Illuminate\Support\Collection;

final class Shelved
{
    public function __construct(private readonly ?Collection $types)
    {
    }

    public function walked(): void
    {
        $this->types->each(fn ($type) => $type?->value);
    }

    public function held(): void
    {
        $this->types?->each(fn ($type) => $type);
    }

    public function given(Collection $types): void
    {
        $types->each(fn ($type) => $type?->value);
    }
}
