<?php

namespace Illuminate\Database\Eloquent;

/**
 * @template TKey of array-key
 * @template TModel of Model
 * @extends \Illuminate\Support\Collection<TKey, TModel>
 */
class Collection extends \Illuminate\Support\Collection
{
    /**
     * @param  array|string  $relations
     * @return $this
     */
    public function load($relations)
    {
        return $this;
    }
}
