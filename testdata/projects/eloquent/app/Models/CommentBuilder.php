<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Builder;

/** @extends Builder<Comment> */
class CommentBuilder extends Builder
{
    public function approved(): static
    {
        return $this;
    }
}
