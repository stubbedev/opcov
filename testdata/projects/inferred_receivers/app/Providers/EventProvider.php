<?php

namespace App\Providers;

use App\Models\Owner;
use App\Models\Task;
use App\Support\Ledger;

class EventProvider
{
    public function boot(): void
    {
        Task::created(function ($task) {
            $task->owner();
        });
        Owner::saving(fn ($owner) => $owner->account());
        Ledger::created(function ($entry) {
            $entry->owner();
        });
    }
}
