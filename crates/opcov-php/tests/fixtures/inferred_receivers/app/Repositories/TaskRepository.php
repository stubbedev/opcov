<?php

namespace App\Repositories;

use App\Models\Task;
use Illuminate\Database\Eloquent\Builder;

class TaskRepository
{
    public function first()
    {
        return Task::query()->first();
    }

    public function make()
    {
        return new Task();
    }

    public function chained()
    {
        return $this->make();
    }

    public function maybe(bool $wanted)
    {
        if ($wanted) {
            return $this->chained();
        }

        return null;
    }

    public function scoped(): Builder
    {
        return Task::query();
    }

    public function unknown(mixed $value)
    {
        return $value;
    }
}
