<?php

namespace Illuminate\Database\Concerns;

/**
 * @template TValue
 */
trait BuildsQueries
{
    /**
     * @param  callable(\Illuminate\Support\Collection<int, TValue>&\Opcov\Laravel\NonEmptyCollection<int, TValue>, int): mixed  $callback
     */
    public function chunk($count, callable $callback) {}

    /**
     * @param  callable(\Illuminate\Support\Collection<int, TValue>&\Opcov\Laravel\NonEmptyCollection<int, TValue>, int): mixed  $callback
     */
    public function chunkById($count, callable $callback, $column = null, $alias = null) {}

    /**
     * @param  callable(\Illuminate\Support\Collection<int, TValue>&\Opcov\Laravel\NonEmptyCollection<int, TValue>, int): mixed  $callback
     */
    public function chunkByIdDesc($count, callable $callback, $column = null, $alias = null) {}

    /**
     * @param  callable(\Illuminate\Support\Collection<int, TValue>&\Opcov\Laravel\NonEmptyCollection<int, TValue>, int): mixed  $callback
     */
    public function orderedChunkById($count, callable $callback, $column = null, $alias = null, $descending = false) {}
}
