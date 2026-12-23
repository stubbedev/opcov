<?php

namespace Illuminate\Database\Query;

use Illuminate\Database\Concerns\BuildsQueries;
use Illuminate\Support\Collection;

class Builder
{
    /** @use \Illuminate\Database\Concerns\BuildsQueries<\stdClass> */
    use BuildsQueries;

    /**
     * @param  int  $page
     * @param  int  $perPage
     * @return $this
     */
    public function forPage($page, $perPage = 15)
    {
        return $this;
    }

    /**
     * @param  int  $perPage
     * @param  int|null  $lastId
     * @param  string  $column
     * @return $this
     */
    public function forPageAfterId($perPage = 15, $lastId = 0, $column = 'id')
    {
        return $this;
    }

    /**
     * @param  array|string  $columns
     * @return \Illuminate\Support\Collection<int, \stdClass>
     */
    public function get($columns = ['*'])
    {
        return new Collection([]);
    }

    /**
     * @param  string  $column
     * @param  mixed  $values
     * @param  string  $boolean
     * @param  bool  $not
     * @return $this
     */
    public function whereIn($column, $values, $boolean = 'and', $not = false)
    {
        return $this;
    }

    /**
     * @param  mixed  $columns
     * @return $this
     */
    public function select($columns = ['*'])
    {
        return $this;
    }

    /**
     * @param  string  $expression
     * @param  array<array-key, mixed>  $bindings
     * @return $this
     */
    public function selectRaw($expression, array $bindings = [])
    {
        return $this;
    }

    /**
     * @param  mixed  $column
     * @return $this
     */
    public function addSelect($column)
    {
        return $this;
    }

    /**
     * @param  string  $table
     * @param  mixed  $first
     * @param  string|null  $operator
     * @param  mixed  $second
     * @return $this
     */
    public function join($table, $first, $operator = null, $second = null)
    {
        return $this;
    }

    /**
     * @param  string  $table
     * @param  mixed  $first
     * @param  string|null  $operator
     * @param  mixed  $second
     * @return $this
     */
    public function leftJoin($table, $first, $operator = null, $second = null)
    {
        return $this;
    }

    /**
     * @param  string  $column
     * @param  string  $direction
     * @return $this
     */
    public function orderBy($column, $direction = 'asc')
    {
        return $this;
    }
}
