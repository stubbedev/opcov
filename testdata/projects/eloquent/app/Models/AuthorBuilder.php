<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Builder;

/** @extends Builder<Author> */
class AuthorBuilder extends Builder
{
    public function active(): static
    {
        return $this;
    }
}
