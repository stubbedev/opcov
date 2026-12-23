<?php

namespace Acme\Kit;

final class Bag
{
    /**
     * @param array<array-key, mixed> $items
     */
    public function __construct(private array $items)
    {
    }

    /**
     * @param callable(mixed): mixed $callback
     * @return Bag
     */
    public function map(callable $callback)
    {
        return new Bag(array_map($callback, $this->items));
    }

    /**
     * @param callable(string, mixed): string $callback
     * @return string
     */
    public function reduce(callable $callback, string $initial)
    {
        return array_reduce($this->items, $callback, $initial);
    }

    /**
     * @param callable(string, mixed): string $callback
     */
    public function fold(callable $callback, string $initial): string
    {
        return array_reduce($this->items, $callback, $initial);
    }

    /**
     * @return string
     */
    public function label(string $key)
    {
        return $key;
    }
}
