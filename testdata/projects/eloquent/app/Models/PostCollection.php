<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Collection;

/** @extends Collection<int, Post> */
class PostCollection extends Collection
{
    public function featured(): static
    {
        return $this;
    }
}
