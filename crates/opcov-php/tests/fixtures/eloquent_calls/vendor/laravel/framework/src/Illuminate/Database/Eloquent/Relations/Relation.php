<?php

namespace Illuminate\Database\Eloquent\Relations;

/**
 * @template TRelatedModel of \Illuminate\Database\Eloquent\Model
 * @template TDeclaringModel of \Illuminate\Database\Eloquent\Model
 * @mixin \Illuminate\Database\Eloquent\Builder<TRelatedModel>
 */
abstract class Relation
{
    /** @return \Illuminate\Database\Eloquent\Collection<int, TRelatedModel> */
    public function get()
    {
        return new \Illuminate\Database\Eloquent\Collection();
    }

    public function __call(string $method, array $arguments): mixed
    {
        return $this;
    }
}
