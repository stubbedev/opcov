<?php

namespace Illuminate\Support;

use Countable;
use IteratorAggregate;
use Traversable;

/**
 * @template TKey of array-key
 *
 * @template-covariant TValue
 *
 * @extends \IteratorAggregate<TKey, TValue>
 */
interface Enumerable extends Countable, IteratorAggregate
{
    /**
     * @return array<TKey, TValue>
     */
    public function all();

    /**
     * @param  (callable(TValue, TKey): bool)|null  $callback
     * @return static
     */
    public function filter(?callable $callback = null);

    /**
     * @return bool
     */
    public function isEmpty();

    /**
     * @return bool
     */
    public function isNotEmpty();

    /**
     * @return static<int, TKey>
     */
    public function keys();

    /**
     * @template TMapValue
     *
     * @param  callable(TValue, TKey): TMapValue  $callback
     * @return static<TKey, TMapValue>
     */
    public function map(callable $callback);

    /**
     * @return static<int, TValue>
     */
    public function values();

    /**
     * @return \Traversable<TKey, TValue>
     */
    public function getIterator(): Traversable;

    /**
     * @return int<0, max>
     */
    public function count(): int;

    /**
     * @return array<TKey, mixed>
     */
    public function toArray();
}
