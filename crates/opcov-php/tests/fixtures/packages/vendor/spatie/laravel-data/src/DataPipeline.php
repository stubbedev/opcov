<?php

namespace Spatie\LaravelData;

class DataPipeline
{
    public static function create(): static
    {
        return new static();
    }

    public function into(string $classString): static
    {
        return $this;
    }
}
