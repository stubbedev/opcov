<?php

namespace Illuminate\Database\Eloquent\Factories;

/**
 * @template TModel of \Illuminate\Database\Eloquent\Model
 */
abstract class Factory
{
    /** @var class-string<TModel>|null */
    protected $model;

    /** @return array<string, mixed> */
    abstract public function definition();

    /** @return static */
    public static function new($attributes = [])
    {
        return (new static())->configure();
    }

    /** @return static */
    public static function times(int $count)
    {
        return static::new();
    }

    /** @return $this */
    public function configure()
    {
        return $this;
    }

    /** @return static */
    public function count(?int $count)
    {
        return $this;
    }

    /** @return static */
    public function state($state)
    {
        return $this;
    }

    /** @return static */
    public function has(self $factory, $relationship = null)
    {
        return $this;
    }

    /** @return TModel */
    public function create($attributes = [])
    {
        throw new \LogicException();
    }

    /** @return TModel */
    public function make($attributes = [])
    {
        throw new \LogicException();
    }

    public function __call($method, $parameters)
    {
        return $this;
    }
}
