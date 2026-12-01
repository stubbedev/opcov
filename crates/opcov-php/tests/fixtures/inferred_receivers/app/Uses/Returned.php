<?php

namespace App\Uses;

use App\Repositories\Finder;
use App\Repositories\TaskRepository;

class Returned
{
    public function run(TaskRepository $tasks, Finder $finder): void
    {
        $tasks->first()->owner();
        $tasks->make()->owner();
        $tasks->chained()->owner();
        $tasks->maybe(true)?->owner();
        $tasks->unknown(1)->owner();
        $finder->found()->owner();
        $finder->found()->account();
        $tasks->scoped()->first()->owner();
        $finder->query()->first()->owner();
        $finder->query()->first()->account();
    }
}
