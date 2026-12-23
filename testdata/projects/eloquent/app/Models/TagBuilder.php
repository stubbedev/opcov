<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Builder;

/** @extends Builder<Tag> */
class TagBuilder extends Builder
{
    public function popular(): static
    {
        return $this;
    }
}
