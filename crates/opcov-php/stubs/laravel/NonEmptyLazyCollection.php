<?php

namespace Opcov\Laravel;

use Illuminate\Support\LazyCollection;

/**
 * @template TKey of array-key
 *
 * @template-covariant TValue
 */
interface NonEmptyLazyCollection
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
     * @return LazyCollection<int, TKey>&NonEmptyLazyCollection<int, TKey>
     */
    public function keys();

    /**
     * @param  int<1, max>  $size
     * @return LazyCollection<int, LazyCollection<TKey, TValue>&NonEmptyLazyCollection<TKey, TValue>>&NonEmptyLazyCollection<int, LazyCollection<TKey, TValue>&NonEmptyLazyCollection<TKey, TValue>>
     */
    public function chunk($size);
}
