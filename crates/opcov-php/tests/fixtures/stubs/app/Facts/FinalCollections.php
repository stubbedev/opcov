<?php

namespace App\Facts;

use App\Collections\Clients;
use App\Models\File;

final class FinalCollections
{
    public function guarded(Clients $clients): int
    {
        if ($clients->isEmpty()) {
            return 1;
        }
        if ($clients->first() === null) {
            return 2;
        }
        return 0;
    }

    public function notEmpty(Clients $clients): int
    {
        if ($clients->isNotEmpty()) {
            return 1;
        }
        return 0;
    }

    public function ended(Clients $clients): void
    {
        if ($clients->isEmpty()) {
            return;
        }
        $clients->each(fn (File $file): bool => $file->exists);
    }

    public function looped(Clients $clients): int
    {
        if ($clients->isEmpty()) {
            return 0;
        }
        $count = 0;
        foreach ($clients->all() as $client) {
            $count++;
        }
        return $count;
    }
}
