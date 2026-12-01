<?php

namespace Illuminate\Support\Traits;

/**
 * @template TKey of array-key
 *
 * @template-covariant TValue
 */
trait EnumeratesValues
{
    /**
     * @return bool
     */
    public function isNotEmpty()
    {
        return ! $this->isEmpty();
    }

    /**
     * @return array<TKey, mixed>
     */
    public function toArray()
    {
        return $this->map(fn ($value) => $value)->all();
    }

    /**
     * @param  mixed  $items
     * @return array<TKey, TValue>
     */
    protected function getArrayableItems($items)
    {
        return is_array($items) ? $items : iterator_to_array($items);
    }
}
