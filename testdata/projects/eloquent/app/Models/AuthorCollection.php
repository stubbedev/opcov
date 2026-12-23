<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Collection;

/** @extends Collection<int, Author> */
class AuthorCollection extends Collection
{
    public function ranked(): static
    {
        return $this;
    }
}
