<?php

namespace Illuminate\Database\Eloquent;

abstract class Model
{
    use Concerns\HasAttributes;
    use Concerns\HasTimestamps;

    /** @use HasCollection<\Illuminate\Database\Eloquent\Collection<array-key, static&self>> */
    use HasCollection;

    const CREATED_AT = 'created_at';

    const UPDATED_AT = 'updated_at';

    /** @var class-string<\Illuminate\Database\Eloquent\Builder<*>> */
    protected static string $builder = Builder::class;

    /** @var class-string<\Illuminate\Database\Eloquent\Collection<*, *>> */
    protected static string $collectionClass = Collection::class;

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

    /**
     * @param  \Illuminate\Database\Query\Builder|null  $query
     * @return Builder<*>
     */
    public function newEloquentBuilder($query)
    {
        return new static::$builder($query);
    }

    /** @return Collection<int, static> */
    public static function all()
    {
        return (new static())->newQuery()->get();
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

    protected function increment(string $column, float|int $amount = 1): int
    {
        return 0;
    }

    public function __get(string $key): mixed
    {
        return null;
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
