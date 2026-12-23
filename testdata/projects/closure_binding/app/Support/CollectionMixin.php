<?php

namespace App\Support;

class CollectionMixin
{
    public function firstItems()
    {
        return function () {
            return $this->items;
        };
    }
}
