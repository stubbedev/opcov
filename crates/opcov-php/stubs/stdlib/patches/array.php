<?php

/**
 * @template K as array-key
 * @template V
 *
 * @param array<K, V> $array
 * @param int<1, max> $length
 *
 * @return ($array is non-empty-array ? ($length is positive-int ? ($preserve_keys is true ? non-empty-list<non-empty-array<K, V>> : non-empty-list<non-empty-list<V>>) : ($preserve_keys is true ? list<non-empty-array<K, V>> : list<non-empty-list<V>>)) : ($preserve_keys is true ? list<non-empty-array<K, V>> : list<non-empty-list<V>>))
 *
 * @pure
 */
function array_chunk(array $array, int $length, bool $preserve_keys = false): array {}
