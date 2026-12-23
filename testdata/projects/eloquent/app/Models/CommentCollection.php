<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Collection;

/** @extends Collection<int, Comment> */
class CommentCollection extends Collection
{
    public function pending(): static
    {
        return $this;
    }
}
