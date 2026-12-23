<?php

namespace App\Uses;

use App\Models\Project;
use App\Models\Task;

class Reorder
{
    public function byQuery(string $by): void
    {
        foreach (Task::query()->get()->sortBy($by) as $position => $task) {
            $task->update(['position' => $position]);
        }
    }

    public function byRelation(Project $project, string $by): void
    {
        foreach ($project->tasks->sortBy($by)->values() as $position => $task) {
            $task->update(['position' => $position]);
        }
    }

    public function mapped(Project $project): void
    {
        $kept = $project->tasks()->get()->filter(fn (Task $task): bool => true)->map(fn (Task $task): Task => $task);
        foreach ($kept as $task) {
            $task->update([]);
        }
    }
}
