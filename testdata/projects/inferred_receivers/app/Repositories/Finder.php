<?php

namespace App\Repositories;

use App\Models\Task;
use Illuminate\Database\Eloquent\Builder;

class Finder
{
    public function found()
    {
        return new Task();
    }

    public function query(): Builder
    {
        return Task::query();
    }
}
