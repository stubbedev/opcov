<?php

namespace Illuminate\Database\Eloquent;

abstract class Model
{
    protected static string $builder = Builder::class;

    public $exists = false;

    protected $attributes = [];

    public function newInstance($attributes = [], $exists = false)
    {
        $model = new static;

        $model->exists = $exists;

        return $model;
    }

    public function newFromBuilder($attributes = [], $connection = null)
    {
        $model = $this->newInstance([], true);

        $model->attributes = (array) $attributes;

        return $model;
    }

    public function newQuery()
    {
        return $this->newQueryWithoutScopes();
    }

    public function newQueryWithoutScopes()
    {
        return $this->newModelQuery();
    }

    public function newModelQuery()
    {
        return $this->newEloquentBuilder(null)->setModel($this);
    }

    public function newEloquentBuilder($query)
    {
        return new static::$builder($query);
    }

    public function __call($method, $parameters)
    {
        return $this->newQuery()->$method(...$parameters);
    }

    public static function __callStatic($method, $parameters)
    {
        return (new static)->$method(...$parameters);
    }
}
