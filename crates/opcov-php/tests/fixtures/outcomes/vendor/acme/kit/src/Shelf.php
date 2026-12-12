<?php

namespace Acme\Kit;

use ArrayIterator;
use IteratorAggregate;
use Traversable;

/**
 * @template TValue
 *
 * @implements IteratorAggregate<int, TValue>
 */
final class Shelf implements IteratorAggregate
{
    /**
     * @param list<TValue> $items
     */
    public function __construct(private array $items)
    {
    }

    /**
     * @param TValue $item
     */
    public function add(mixed $item): void
    {
        $this->items[] = $item;
    }

    /**
     * @param TValue $item
     *
     * @psalm-mutation-free
     */
    public function holds(mixed $item): bool
    {
        return in_array($item, $this->items, true);
    }

    /**
     * @param callable(TValue): TValue $callback
     */
    public function transform(callable $callback): void
    {
        $this->items = array_map($callback, $this->items);
    }

    /**
     * @return Traversable<int, TValue>
     */
    public function getIterator(): Traversable
    {
        return new ArrayIterator($this->items);
    }
}
