<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Builder;

trait Publishable
{
    /** @param Builder<static> $query */
    public function scopeLive(Builder $query): void
    {
    }
}
