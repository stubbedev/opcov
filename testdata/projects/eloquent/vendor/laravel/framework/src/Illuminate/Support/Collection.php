<?php

namespace Illuminate\Support;

/**
 * @template TKey of array-key
 * @template TValue
 */
class Collection
{
    /** @return TValue|null */
    public function first()
    {
        return null;
    }

    /** @return $this */
    public function sort()
    {
        return $this;
    }
}
