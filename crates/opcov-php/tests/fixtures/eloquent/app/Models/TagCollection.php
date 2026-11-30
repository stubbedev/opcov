<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Collection;

/** @extends Collection<int, Tag> */
class TagCollection extends Collection
{
    public function trending(): static
    {
        return $this;
    }
}
