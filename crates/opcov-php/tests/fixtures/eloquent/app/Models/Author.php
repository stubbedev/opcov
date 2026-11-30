<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Model;

class Author extends Model
{
    public function newEloquentBuilder($query): AuthorBuilder
    {
        return new AuthorBuilder();
    }

    public function newCollection(array $models = []): AuthorCollection
    {
        return new AuthorCollection();
    }

    protected function casts(): array
    {
        return ['born_at' => 'datetime'];
    }
}
