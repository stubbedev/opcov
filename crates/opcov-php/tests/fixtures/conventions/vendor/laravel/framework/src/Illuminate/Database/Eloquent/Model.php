<?php

namespace Illuminate\Database\Eloquent;

use Illuminate\Contracts\Support\Arrayable;
use Illuminate\Contracts\Support\Jsonable;
use JsonSerializable;

abstract class Model implements Arrayable, Jsonable, JsonSerializable
{
    public function toArray()
    {
        return array_merge($this->attributesToArray(), $this->relationsToArray());
    }

    public function attributesToArray()
    {
        return [];
    }

    public function relationsToArray()
    {
        return [];
    }

    public function toJson($options = 0)
    {
        return json_encode($this->jsonSerialize(), $options);
    }

    public function toPrettyJson(int $options = 0)
    {
        return $this->toJson(JSON_PRETTY_PRINT | $options);
    }

    public function jsonSerialize(): mixed
    {
        return $this->toArray();
    }

    public function __toString()
    {
        return $this->toJson();
    }

    /** @return Builder<static> */
    public static function query()
    {
        return (new static())->newQuery();
    }

    /** @return Builder<static> */
    public function newQuery()
    {
        return $this->newEloquentBuilder(null);
    }

    /** @return Builder<static> */
    public function newEloquentBuilder($query)
    {
        return new Builder();
    }

    public function save(): bool
    {
        return true;
    }

    public function delete(): bool
    {
        return true;
    }

    /**
     * @template TRelated of Model
     * @param class-string<TRelated> $related
     * @return Relations\HasMany<TRelated, $this>
     */
    public function hasMany(string $related)
    {
        return new Relations\HasMany();
    }

    public static function __callStatic(string $method, array $arguments): mixed
    {
        return (new static())->$method(...$arguments);
    }

    public function __call(string $method, array $arguments): mixed
    {
        return $this->newQuery()->$method(...$arguments);
    }
}
