<?php

namespace Illuminate\Support;

use ArrayIterator;
use Illuminate\Support\Traits\EnumeratesValues;
use Traversable;

/**
 * @template TKey of array-key
 *
 * @template-covariant TValue
 *
 * @implements \Illuminate\Support\Enumerable<TKey, TValue>
 */
class Collection implements Enumerable
{
    /**
     * @use \Illuminate\Support\Traits\EnumeratesValues<TKey, TValue>
     */
    use EnumeratesValues;

    /**
     * @var array<TKey, TValue>
     */
    protected $items = [];

    /**
     * @param  iterable<TKey, TValue>|null  $items
     */
    public function __construct($items = [])
    {
        $this->items = $this->getArrayableItems($items);
    }

    /**
     * @param  iterable<TKey, TValue>|null  $items
     * @return static
     */
    protected function newInstance($items = [])
    {
        return new static($items);
    }

    /**
     * @return array<TKey, TValue>
     */
    public function all()
    {
        return $this->items;
    }

    /**
     * @param  (callable(TValue, TKey): bool)|null  $callback
     * @return static
     */
    public function filter(?callable $callback = null)
    {
        if ($callback) {
            return $this->newInstance(array_filter($this->items, $callback, ARRAY_FILTER_USE_BOTH));
        }

        return $this->newInstance(array_filter($this->items));
    }

    /**
     * @return bool
     */
    public function isEmpty()
    {
        return empty($this->items);
    }

    /**
     * @return static<int, TKey>
     */
    public function keys()
    {
        return $this->newInstance(array_keys($this->items));
    }

    /**
     * @template TMapValue
     *
     * @param  callable(TValue, TKey): TMapValue  $callback
     * @return static<TKey, TMapValue>
     */
    public function map(callable $callback)
    {
        $keys = array_keys($this->items);

        return $this->newInstance(array_combine($keys, array_map($callback, $this->items, $keys)));
    }

    /**
     * @return static<int, TValue>
     */
    public function values()
    {
        return $this->newInstance(array_values($this->items));
    }

    /**
     * @return \ArrayIterator<TKey, TValue>
     */
    public function getIterator(): Traversable
    {
        return new ArrayIterator($this->items);
    }

    /**
     * @return int<0, max>
     */
    public function count(): int
    {
        return count($this->items);
    }
}
