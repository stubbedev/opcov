<?php

namespace Illuminate\Support;

/**
 * @template TKey of array-key
 * @template-covariant TValue
 *
 * @implements \IteratorAggregate<TKey, TValue>
 */
class Collection implements \IteratorAggregate
{
    public function getIterator(): \ArrayIterator
    {
        return new \ArrayIterator([]);
    }
}
