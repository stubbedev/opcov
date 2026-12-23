<?php

namespace Illuminate\Database\Eloquent;

abstract class Model implements \JsonSerializable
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

    /** @var array<int, string> */
    protected $touches = [];

    public function __construct(array $attributes = [])
    {
        $this->fill($attributes);
    }

    protected static function booting()
    {
    }

    protected static function boot()
    {
    }

    protected static function booted()
    {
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
     * @param  array|string  $relations
     * @return Builder<static>
     */
    public static function with($relations)
    {
        return static::query();
    }

    /**
     * @param  array|string  $relations
     * @return $this
     */
    public function load($relations)
    {
        return $this;
    }

    /**
     * @param  string  $relation
     * @param  array  $relations
     * @return $this
     */
    public function loadMorph($relation, $relations)
    {
        return $this;
    }

    /**
     * @param  string|array|object  $classes
     * @return void
     */
    public static function observe($classes)
    {
    }

    /**
     * @param  \Illuminate\Database\Eloquent\Scope|\Closure|string  $scope
     * @return mixed
     */
    public static function addGlobalScope($scope, $implementation = null)
    {
        return null;
    }

    /**
     * @param  \Closure|string  $callback
     * @return void
     */
    public static function creating($callback)
    {
    }

    /** @return $this */
    public function fill(array $attributes)
    {
        return $this;
    }

    /** @return bool */
    public function update(array $attributes = [])
    {
        return true;
    }

    /** @return bool */
    public function save(array $options = [])
    {
        return true;
    }

    /** @return bool|null */
    public function delete()
    {
        return true;
    }

    /** @return void */
    public function touch()
    {
    }

    /** @return array<string, mixed> */
    public function toArray()
    {
        return [];
    }

    /** @return string */
    public function toJson($options = 0)
    {
        return '';
    }

    public function jsonSerialize(): mixed
    {
        return $this->toArray();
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

    /**
     * @template TRelated of Model
     * @param class-string<TRelated> $related
     * @return Relations\BelongsTo<TRelated, $this>
     */
    public function belongsTo(string $related)
    {
        return new Relations\BelongsTo();
    }

    protected function increment(string $column, float|int $amount = 1): int
    {
        return 0;
    }

    public function __get(string $key): mixed
    {
        return null;
    }

    public function __set(string $key, mixed $value): void
    {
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
