<?php

namespace App\Facts;

use App\Models\File;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Illuminate\Support\Collection;

final class Guards
{
    private bool $flag = false;

    /** @param Collection<int, File> $clients */
    public function handle(Collection $clients): int
    {
        if ($clients->isEmpty()) {
            return 1;
        }

        $isExecuting = $this->flag;
        $untagged = 0;
        $failedClientIds = [];
        $this->touch();

        if ($clients->first() === null) {
            return 2;
        }

        return $clients->isEmpty() ? 3 : 0;
    }

    /** @param EloquentCollection<int, File> $files */
    public function notEmpty(EloquentCollection $files): void
    {
        if (!$files->isNotEmpty()) {
            return;
        }
        if (!$files->last()) {
            return;
        }
    }

    /** @param Collection<int, File> $files */
    public function popped(Collection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $files->pop();
        if ($files->isEmpty()) {
            return;
        }
    }

    /** @param Collection<int, File> $files */
    public function unguarded(Collection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
    }

    /** @param Collection<int, File> $files */
    public function filtered(Collection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $kept = $files->filter(fn (File $file): bool => $file->exists);
        if (!$kept->first()) {
            return;
        }
    }

    private function touch(): void
    {
    }
}
