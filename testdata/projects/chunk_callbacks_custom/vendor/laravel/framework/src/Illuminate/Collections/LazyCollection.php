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
     * @return \Traversable<TKey, TValue>
     */
    public function getIterator(): Traversable
    {
        return new ArrayIterator($this->source);
    }
}
