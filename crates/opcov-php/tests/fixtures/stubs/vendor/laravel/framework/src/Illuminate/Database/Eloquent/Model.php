<?php

namespace Illuminate\Database\Eloquent;

abstract class Model
{
    /**
     * @var string|null
     */
    protected $table;

    /**
     * @var string
     */
    protected $primaryKey = 'id';

    /**
     * @var string
     */
    protected $keyType = 'int';

    /**
     * @var string|null
     */
    protected $connection;

    /**
     * @var array<string, string>
     */
    protected $casts = [];

    /**
     * @return \Illuminate\Database\Eloquent\Builder<static>
     */
    public static function query()
    {
        return (new static)->newQuery();
    }

    /**
     * @return \Illuminate\Database\Eloquent\Builder<static>
     */
    public function newQuery()
    {
        return new Builder();
    }

    /**
     * @return string
     */
    public function getTable()
    {
        return $this->table ?? '';
    }

    /**
     * @return string
     */
    public function getKeyName()
    {
        return $this->primaryKey;
    }

    /**
     * @return string
     */
    public function getForeignKey()
    {
        return $this->getKeyName();
    }

    /**
     * @return string|null
     */
    public function getConnectionName()
    {
        return $this->connection;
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
        return (new static)->$method(...$parameters);
    }
}
