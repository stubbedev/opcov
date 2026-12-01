<?php

namespace App\Uses;

use App\Models\Project;
use App\Models\Task;
use Illuminate\Support\Collection;

class Owners
{
    public function accounts(Project $project): void
    {
        $project->tasks()->chunkById(500, function (Collection $tasks): void {
            foreach ($tasks as $task) {
                $account = $task->owner?->account;
            }
        });
    }

    public function arrow(Project $project): void
    {
        $project->tasks()->chunk(10, fn (Collection $tasks): ?bool => $tasks->first()?->update([]));
    }

    public function untyped(): void
    {
        Task::query()->chunk(100, function ($tasks): void {
            foreach ($tasks as $task) {
                $task->update([]);
            }
        });
    }
}
