<?php

namespace App\Issues;

use App\Models\File;
use Illuminate\Support\Collection;

final class ChunkVersions
{
    /** @param list<int> $sourceFileIds */
    public function copy(array $sourceFileIds, int $copyFromClient): void
    {
        File::query()->whereIntegerInRaw('file_id', $sourceFileIds)
            ->orderBy('file_id')
            ->orderBy('version')
            ->chunk(500, function (Collection $versions) use ($copyFromClient): void {
                $copied = 0;
                foreach ($versions as $version) {
                    $copied += $copyFromClient;
                }
            });
    }

    /** @param list<int> $sourceFileIds */
    public function copyAfterCall(array $sourceFileIds): void
    {
        File::query()->whereIntegerInRaw('file_id', $sourceFileIds)
            ->chunk(500, function (Collection $versions): void {
                $this->prepare();
                foreach ($versions as $preparedVersion) {
                }
            });
    }

    private function prepare(): void
    {
    }
}
