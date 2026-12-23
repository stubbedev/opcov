<?php

namespace App\Uses;

use App\Models\Task;

final class Ids
{
    public function rename(array &$data): void
    {
        foreach ($data as &$value) {
            unset($value->id);
        }
    }

    public function fromRow(object $row): string
    {
        return (string) $row->id;
    }

    public function owner(Task $task): mixed
    {
        return $task->owner->id;
    }
}
