<?php

namespace App\Uses;

use App\Models\SavedDownloadSourceFolder;
use App\Resources\GuideResource;
use Illuminate\Support\Collection;

class DownloadTemplates
{
    /**
     * @param  Collection<int, GuideResource>  $guides
     * @return array<int, array<string, mixed>>
     */
    public function collection(Collection $guides): array
    {
        $plain = $guides->map(fn (SavedDownloadSourceFolder $folder): array => $folder->toArray());
        $remainder = $guides->map(fn (SavedDownloadSourceFolder|iterable $folder): array => $folder->toArray());

        return [...$plain->all(), ...$remainder->all()];
    }
}
