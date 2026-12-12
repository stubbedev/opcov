<?php

namespace App\Facts;

use App\Models\File;
use App\Models\Tagged;
use Illuminate\Support\Collection;

final class PassThroughs
{
    /** @param Collection<int, File> $files */
    public function kept(Collection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
        foreach ($files->map(fn (File $file): int => 1) as $one) {
            if ($one === 1) {
                continue;
            }
        }
        foreach ($files->values() as $value) {
        }
        foreach ($files->keyBy('id') as $keyed) {
        }
        foreach ($files->toArray() as $listed) {
        }
        foreach ($files->groupBy('client_id') as $grouped) {
        }
        foreach ($files->groupBy('client.name') as $nested) {
        }
        foreach ($files->filter(fn (File $file): bool => $file->exists) as $filtered) {
        }
    }

    /** @param Collection<int, Tagged> $tagged */
    public function arrayKeyed(Collection $tagged): void
    {
        if ($tagged->isEmpty()) {
            return;
        }
        foreach ($tagged->groupBy('tags') as $byTag) {
        }
        foreach ($tagged->groupBy('label') as $byLabel) {
        }
    }

    /** @param Collection<int, \stdClass> $rows */
    public function decoded(Collection $rows): void
    {
        if ($rows->isEmpty()) {
            return;
        }
        foreach ($rows->groupBy('tags') as $byDecodedTag) {
        }
    }
}
