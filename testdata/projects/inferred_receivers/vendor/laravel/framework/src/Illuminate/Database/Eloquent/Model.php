<?php

namespace Illuminate\Database\Eloquent;

abstract class Model
{
    use Concerns\HasEvents;

    /** @return \Illuminate\Database\Eloquent\Builder<static> */
    public static function query()
    {
        return (new static())->newQuery();
    }

    /** @return \Illuminate\Database\Eloquent\Builder<static> */
    public function newQuery()
    {
        return new Builder();
    }

    /**
     * @param  array  $attributes
     * @param  array  $options
     * @return bool
     */
    public function update(array $attributes = [], array $options = [])
    {
        return true;
    }

    /**
     * @template TRelatedModel of \Illuminate\Database\Eloquent\Model
     *
     * @param  class-string<TRelatedModel>  $related
     * @return \Illuminate\Database\Eloquent\Relations\HasMany<TRelatedModel, $this>
     */
    public function hasMany($related, $foreignKey = null, $localKey = null)
    {
        return new Relations\HasMany();
    }

    /**
     * @template TRelatedModel of \Illuminate\Database\Eloquent\Model
     *
     * @param  class-string<TRelatedModel>  $related
     * @return \Illuminate\Database\Eloquent\Relations\BelongsTo<TRelatedModel, $this>
     */
    public function belongsTo($related, $foreignKey = null, $ownerKey = null, $relation = null)
    {
        return new Relations\BelongsTo();
    }

    /**
     * @param  string  $key
     * @return mixed
     */
    public function __get($key)
    {
        return null;
    }

    /**
     * @param  string  $method
     * @param  array  $parameters
     * @return mixed
     */
    public function __call($method, $parameters)
    {
        return $this->newQuery()->$method(...$parameters);
    }

    /**
     * @param  string  $method
     * @param  array  $parameters
     * @return mixed
     */
    public static function __callStatic($method, $parameters)
    {
        return (new static())->$method(...$parameters);
    }
}
