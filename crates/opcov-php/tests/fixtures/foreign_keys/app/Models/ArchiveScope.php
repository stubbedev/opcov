<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Scope;

final class ArchiveScope implements Scope
{
    public function apply(Builder $builder, Model $model)
    {
    }
}
