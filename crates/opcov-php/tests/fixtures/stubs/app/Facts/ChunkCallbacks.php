<?php

namespace App\Facts;

use App\Models\File;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Illuminate\Support\Collection;

final class ChunkCallbacks
{
    public function lastOfChunkById(): void
    {
        File::query()->chunkById(100, function (Collection $files): void {
            $lastFile = $files->last();
            if (!$lastFile) {
                throw new \RuntimeException('Empty chunk while collecting boundaries');
            }
        });
    }

    public function firstOfEloquentChunk(): void
    {
        File::query()->chunk(100, function (EloquentCollection $files): void {
            $firstFile = $files->first();
            if (!$firstFile) {
                return;
            }
        });
    }

    public function untypedChunk(): void
    {
        File::query()->chunk(100, function ($files): void {
            if ($files->isEmpty()) {
                return;
            }
        });
    }

    public function versionsChunk(): void
    {
        File::query()->chunk(500, function (Collection $versions): void {
            $copied = 0;
            if ($versions->isEmpty()) {
                return;
            }
        });
    }

    public function filteredFirst(): void
    {
        File::query()->chunkById(100, function (Collection $files): void {
            if (!$files->first(fn (File $file): bool => $file->exists)) {
                return;
            }
        });
    }
}
