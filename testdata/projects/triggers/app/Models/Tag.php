<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;

class Tag extends Model
{
    /** @param Builder<Tag> $query */
    public function scopeRanked(Builder $query): void
    {
    }
}
