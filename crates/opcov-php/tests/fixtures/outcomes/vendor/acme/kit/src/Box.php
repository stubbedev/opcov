<?php

namespace Acme\Kit;

/**
 * @template TValue
 */
final class Box
{
    /**
     * @param TValue $value
     */
    public function __construct(private mixed $value)
    {
    }

    /**
     * @return TValue
     */
    public function get(): mixed
    {
        return $this->value;
    }

    /**
     * @param TValue $value
     */
    public function set(mixed $value): void
    {
        $this->value = $value;
    }
}
