<?php

use Illuminate\Support\Collection;

if (! function_exists('collect')) {
    /**
     * @template TKey of array-key
     * @template TValue
     *
     * @param  iterable<TKey, TValue>|null  $value
     * @return \Illuminate\Support\Collection<TKey, TValue>
     */
    function collect($value = [])
    {
        return new Collection($value);
    }
}
