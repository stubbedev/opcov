<?php

namespace App\Disablers;

use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;

final class HydratedModel extends Model
{
    public static function restore(array $rows): mixed
    {
        return static::hydrate($rows);
    }

    public function fromQuery(Builder $query, array $rows): mixed
    {
        return $query->hydrate($rows);
    }
}
