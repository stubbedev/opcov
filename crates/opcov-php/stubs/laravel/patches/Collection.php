<?php

namespace Illuminate\Support;

/**
 * @template TKey of array-key
 *
 * @template-covariant TValue
 */
class Collection
{
    /**
     * @psalm-assert-if-false \Opcov\Laravel\NonEmptyCollection<TKey, TValue> $this
     *
     * @return bool
     */
    public function isEmpty() {}

    /**
     * @psalm-assert-if-true \Opcov\Laravel\NonEmptyCollection<TKey, TValue> $this
     *
     * @return bool
     */
    public function isNotEmpty() {}

    /**
     * @this-out static
     */
    public function forget($keys) {}

    /**
     * @this-out static
     */
    public function pop($count = 1) {}

    /**
     * @this-out static
     */
    public function pull($key, $default = null) {}

    /**
     * @this-out static
     */
    public function shift($count = 1) {}

    /**
     * @this-out static
     */
    public function splice($offset, $length = null, $replacement = []) {}
}
