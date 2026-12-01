<?php

namespace Illuminate\Support;

/**
 * @template TKey of array-key
 * @template TValue
 */
class Collection implements \JsonSerializable
{
    /** @return TValue|null */
    public function first()
    {
        return null;
    }

    /** @return array<TKey, mixed> */
    public function toArray()
    {
        return [];
    }

    public function jsonSerialize(): array
    {
        return [];
    }
}
