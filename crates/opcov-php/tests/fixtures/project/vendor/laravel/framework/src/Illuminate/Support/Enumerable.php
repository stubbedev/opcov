<?php

namespace Illuminate\Support;

/**
 * @template TKey of array-key
 * @template-covariant TValue
 * @extends \IteratorAggregate<TKey, TValue>
 */
interface Enumerable extends \IteratorAggregate
{
}
