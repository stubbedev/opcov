<?php

namespace Illuminate\Support;

use Illuminate\Support\Traits\TransformsToResourceCollection;

/**
 * @template TKey of array-key
 * @template-covariant TValue
 *
 * @implements \Illuminate\Support\Enumerable<TKey, TValue>
 */
class Collection implements Enumerable
{
    use TransformsToResourceCollection;

    public function __construct($items = [])
    {
    }

    public function map(callable $callback)
    {
        return $this;
    }
}
