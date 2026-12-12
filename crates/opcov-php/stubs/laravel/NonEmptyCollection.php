<?php

namespace Opcov\Laravel;

use Illuminate\Support\Collection;

/**
 * @template TKey of array-key
 *
 * @template-covariant TValue
 */
interface NonEmptyCollection
{
    /**
     * @return false
     */
    public function isEmpty();

    /**
     * @return true
     */
    public function isNotEmpty();

    /**
     * @return int<1, max>
     */
    public function count();

    /**
     * @return TValue
     */
    public function first();

    /**
     * @return TValue
     */
    public function last();

    /**
     * @return non-empty-array<TKey, TValue>
     */
    public function all();

    /**
     * @return Collection<int, TKey>&NonEmptyCollection<int, TKey>
     */
    public function keys();

    /**
     * @param  int<1, max>  $size
     * @return Collection<int, Collection<TKey, TValue>&NonEmptyCollection<TKey, TValue>>&NonEmptyCollection<int, Collection<TKey, TValue>&NonEmptyCollection<TKey, TValue>>
     */
    public function chunk($size);
}
