<?php

namespace App;

use Closure;

final class Deferred
{
    /** @var Closure(CleanType): string */
    private Closure $format;

    /**
     * @param Closure(CleanType): string $format
     */
    public function __construct(Closure $format)
    {
        $this->format = $format;
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function apply(array $map, string $key): string
    {
        return ($this->format)($map[$key]);
    }

    public static function constructed(): self
    {
        return new self(fn ($type) => $type?->value);
    }
}
