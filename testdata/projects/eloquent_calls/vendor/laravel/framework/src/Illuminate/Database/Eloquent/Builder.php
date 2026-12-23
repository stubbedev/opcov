<?php

namespace Illuminate\Database\Eloquent;

/**
 * @template TModel of Model
 * @mixin \Illuminate\Database\Query\Builder
 */
class Builder
{
    /** @return $this */
    public function where(string $column, mixed $value = null)
    {
        return $this;
    }

    /**
     * @param  array|string  $relations
     * @param  (\Closure(\Illuminate\Database\Eloquent\Relations\Relation<*,*,*>): mixed)|string|null  $callback
     * @return $this
     */
    public function with($relations, $callback = null)
    {
        return $this;
    }

    /**
     * @param  string  $relation
     * @return $this
     */
    public function whereHas($relation, ?\Closure $callback = null)
    {
        return $this;
    }

    /**
     * @param  mixed  $relations
     * @return $this
     */
    public function withCount($relations)
    {
        return $this;
    }

    /**
     * @param  \Illuminate\Database\Eloquent\Model|\Illuminate\Database\Eloquent\Collection<array-key, \Illuminate\Database\Eloquent\Model>  $related
     * @param  string|null  $relationshipName
     * @return $this
     */
    public function whereBelongsTo($related, $relationshipName = null, $boolean = 'and')
    {
        return $this;
    }

    /** @return TModel|null */
    public function first()
    {
        return null;
    }

    /** @return Collection<int, TModel> */
    public function get()
    {
        return new Collection();
    }

    /** @return int */
    public function count()
    {
        return 0;
    }

    /** @return TModel */
    public function create(array $attributes = [])
    {
        throw new \LogicException();
    }

    /** @return int */
    public function update(array $values)
    {
        return 0;
    }

    public function __call(string $method, array $arguments): mixed
    {
        return $this;
    }
}
