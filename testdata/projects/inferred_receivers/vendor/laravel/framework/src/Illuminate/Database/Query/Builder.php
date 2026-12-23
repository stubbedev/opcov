<?php

namespace Illuminate\Database\Query;

use Illuminate\Database\Concerns\BuildsQueries;
use Illuminate\Support\Collection;

class Builder
{
    /** @use \Illuminate\Database\Concerns\BuildsQueries<\stdClass> */
    use BuildsQueries;

    /**
     * @param  mixed  $columns
     * @return $this
     */
    public function select($columns = ['*'])
    {
        return $this;
    }

    /**
     * @param  int  $value
     * @return $this
     */
    public function limit($value)
    {
        return $this;
    }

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
}
