<?php

namespace Illuminate\Database\Query;

class Builder
{
    /**
     * @param  string  $expression
     * @return $this
     */
    public function selectRaw($expression, array $bindings = [])
    {
        return $this;
    }

    /**
     * @param  string  $table
     * @param  string|null  $as
     * @return $this
     */
    public function from($table, $as = null)
    {
        return $this;
    }

    /**
     * @param  string  $first
     * @param  string|null  $operator
     * @param  string|null  $second
     * @return $this
     */
    public function whereColumn($first, $operator = null, $second = null, $boolean = 'and')
    {
        return $this;
    }

    /**
     * @param  (\Closure(\Illuminate\Database\Query\Builder): mixed)|\Illuminate\Database\Query\Builder|\Illuminate\Database\Eloquent\Builder<*>  $callback
     * @return $this
     */
    public function whereExists($callback, $boolean = 'and', $not = false)
    {
        return $this;
    }

    /**
     * @param  string  $column
     * @param  mixed  $values
     * @return $this
     */
    public function whereIn($column, $values, $boolean = 'and', $not = false)
    {
        return $this;
    }
}
