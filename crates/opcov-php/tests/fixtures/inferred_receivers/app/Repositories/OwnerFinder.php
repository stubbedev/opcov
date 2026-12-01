<?php

namespace App\Repositories;

use App\Models\Owner;
use Illuminate\Database\Eloquent\Builder;

class OwnerFinder extends Finder
{
    public function found()
    {
        return new Owner();
    }

    public function query(): Builder
    {
        return Owner::query();
    }
}
