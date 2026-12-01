<?php

namespace Symfony\Component\Finder;

class Finder implements \IteratorAggregate
{
    public static function create(): static
    {
        return new static();
    }

    public function files(): static
    {
        return $this;
    }

    public function in(string|array $dirs): static
    {
        return $this;
    }

    public function name(string|array $patterns): static
    {
        return $this;
    }

    public function getIterator(): \Iterator
    {
        return new \ArrayIterator([]);
    }
}
