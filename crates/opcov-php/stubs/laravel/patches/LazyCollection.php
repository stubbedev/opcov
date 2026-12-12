<?php

namespace Illuminate\Support;

/**
 * @template TKey of array-key
 *
 * @template-covariant TValue
 */
class LazyCollection
{
    /**
     * @psalm-assert-if-false \Opcov\Laravel\NonEmptyLazyCollection<TKey, TValue> $this
     *
     * @return bool
     */
    public function isEmpty() {}

    /**
     * @psalm-assert-if-true \Opcov\Laravel\NonEmptyLazyCollection<TKey, TValue> $this
     *
     * @return bool
     */
    public function isNotEmpty() {}

    /**
     * @param  int  $size
     * @param  bool  $preserveKeys
     * @return ($preserveKeys is true ? LazyCollection<int, LazyCollection<TKey, TValue>&\Opcov\Laravel\NonEmptyLazyCollection<TKey, TValue>> : LazyCollection<int, LazyCollection<int, TValue>&\Opcov\Laravel\NonEmptyLazyCollection<int, TValue>>)
     */
    public function chunk($size, $preserveKeys = true) {}
}
