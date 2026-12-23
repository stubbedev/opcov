<?php

namespace Illuminate\Database\Eloquent;

/**
 * @template TKey of array-key
 * @template TModel
 * @implements \Illuminate\Support\Enumerable<TKey, TModel>
 */
class Collection implements \Illuminate\Support\Enumerable
{
    /** @return TModel|null */
    public function first()
    {
        return null;
    }

    public function getIterator(): \ArrayIterator
    {
        return new \ArrayIterator([]);
    }
}
