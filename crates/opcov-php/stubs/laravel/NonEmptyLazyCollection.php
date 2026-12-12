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

    /**
     * @return non-empty-array<TKey, mixed>
     */
    public function toArray();

    /**
     * @return NonEmptyLazyCollection<int, TValue>
     */
    public function values();

    /**
     * @template TMapValue
     *
     * @param  callable(TValue, TKey): TMapValue  $callback
     * @return NonEmptyLazyCollection<TKey, TMapValue>
     */
    public function map(callable $callback);

    /**
     * @param  (callable(TValue, TKey): array-key)|array<array-key, mixed>|string  $keyBy
     * @return NonEmptyLazyCollection<array-key, TValue>
     */
    public function keyBy($keyBy);

    /**
     * @param  string  $groupBy
     * @param  bool  $preserveKeys
     * @return NonEmptyLazyCollection<array-key, LazyCollection<array-key, TValue>>
     */
    public function groupBy($groupBy, $preserveKeys = false);
}
