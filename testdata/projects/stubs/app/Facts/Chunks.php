<?php

namespace App\Facts;

use App\Models\File;
use Illuminate\Support\Collection;

final class Chunks
{
    public function chunked(): void
    {
        $files = File::query()->get();
        if ($files->isEmpty()) {
            return;
        }
        $chunks = $files->chunk(100);
        if ($chunks->isEmpty()) {
            return;
        }
        foreach ($chunks as $chunk) {
            if (!$chunk->first()) {
                return;
            }
        }
    }

    /** @param Collection<int, File> $files */
    public function sizedByZero(Collection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $chunks = $files->chunk(0);
        if ($chunks->isEmpty()) {
            return;
        }
    }
}
