<?php

use Illuminate\Support\Collection;

function register_macros(): void
{
    Collection::macro('odds', function () {
        return $this->items;
    });
}
