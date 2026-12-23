<?php

namespace Illuminate\Support;

use Illuminate\Support\Traits\Macroable;

class Collection
{
    use Macroable;

    public function __construct(protected array $items = [])
    {
    }

    /**
     * @param  mixed  $items
     * @return array
     */
    protected function getArrayableItems($items)
    {
        return (array) $items;
    }

    /**
     * @return array
     */
    public function all()
    {
        return $this->items;
    }
}
