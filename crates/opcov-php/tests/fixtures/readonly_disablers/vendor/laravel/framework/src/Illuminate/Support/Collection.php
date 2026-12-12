<?php

namespace Illuminate\Support;

class Collection
{
    public function __construct(protected array $items = [])
    {
    }

    public function each(callable $callback)
    {
        foreach ($this->items as $key => $item) {
            if ($callback($item, $key) === false) {
                break;
            }
        }

        return $this;
    }

    /**
     * @param  callable|string|null  $key
     */
    public function where($key, $operator = null, $value = null)
    {
        return $this;
    }
}
