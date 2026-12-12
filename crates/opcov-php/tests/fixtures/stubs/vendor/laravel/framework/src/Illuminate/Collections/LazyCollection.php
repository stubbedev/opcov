<?php

namespace Illuminate\Support;

use ArrayIterator;
use IteratorAggregate;
use Traversable;

/**
 * @template TKey of array-key
 *
 * @template-covariant TValue
 *
 * @implements \IteratorAggregate<TKey, TValue>
 */
class LazyCollection implements IteratorAggregate
{
    /**
     * @var array<TKey, TValue>
     */
    public $source = [];

    /**
     * @template TMakeKey of array-key
     * @template TMakeValue
     *
     * @param  (\Closure(): \Generator<TMakeKey, TMakeValue, mixed, void>)|iterable<TMakeKey, TMakeValue>|null  $items
     * @return static<TMakeKey, TMakeValue>
     */
    public static function make($items = [])
    {
        return new static();
    }

    /**
     * @return array<TKey, TValue>
     */
    public function all()
    {
        return $this->source;
    }

    /**
     * @return bool
     */
    public function isEmpty()
    {
        return $this->source === [];
    }

    /**
     * @return static<int, TKey>
     */
    public function keys()
    {
        return new static();
    }

    /**
     * @param  int  $size
     * @param  bool  $preserveKeys
     * @return ($preserveKeys is true ? static<int, static> : static<int, static<int, TValue>>)
     */
    public function chunk($size, $preserveKeys = true)
    {
        return new static();
    }

    /**
     * @return \Traversable<TKey, TValue>
     */
    public function getIterator(): Traversable
    {
        return new ArrayIterator($this->source);
    }
}
