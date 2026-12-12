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

    /**
     * @return non-empty-array<TKey, mixed>
     */
    public function toArray();

    /**
     * @return NonEmptyCollection<int, TValue>
     */
    public function values();

    /**
     * @template TMapValue
     *
     * @param  callable(TValue, TKey): TMapValue  $callback
     * @return NonEmptyCollection<TKey, TMapValue>
     */
    public function map(callable $callback);

    /**
     * @param  (callable(TValue, TKey): array-key)|array<array-key, mixed>|string  $keyBy
     * @return NonEmptyCollection<array-key, TValue>
     */
    public function keyBy($keyBy);

    /**
     * @param  string  $groupBy
     * @param  bool  $preserveKeys
     * @return NonEmptyCollection<array-key, Collection<array-key, TValue>>
     */
    public function groupBy($groupBy, $preserveKeys = false);
}
