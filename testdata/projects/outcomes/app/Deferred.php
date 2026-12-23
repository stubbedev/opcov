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
     * @param Closure(CleanType): string $format
     */
    public function using(Closure $format): self
    {
        $this->format = $format;

        return $this;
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

    public function registered(): self
    {
        return $this->using(fn ($type) => $type?->value);
    }

    /**
     * @return list<string>
     */
    public function mapped(): array
    {
        return array_map(fn ($type) => $type?->value, [CleanType::ADMIN, CleanType::SHARED]);
    }

    /**
     * @return list<CleanType>
     */
    public function sorted(): array
    {
        $types = [CleanType::SHARED, CleanType::ADMIN];
        usort($types, fn ($left, $right) => strcmp($left?->value, $right->value));

        return $types;
    }

    public function forwarded(): string
    {
        return call_user_func([$this, 'using'], fn ($type) => $type?->value)->apply([], 'missing');
    }
}
