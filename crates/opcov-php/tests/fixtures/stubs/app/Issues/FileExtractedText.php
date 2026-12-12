<?php

namespace App\Issues;

use Illuminate\Support\Collection;

final class FileExtractedText
{
    private const int MAX_IDS_PER_QUERY = 500;

    /**
     * @param Collection<int, int> $fileIds
     * @return array<int, string>
     */
    public function getDocumentRawContentByFileIds(int $clientId, Collection $fileIds): array
    {
        if ($fileIds->isEmpty()) {
            return [];
        }

        $contentByFileId = [];
        foreach ($fileIds->chunk(self::MAX_IDS_PER_QUERY) as $fileIdChunk) {
            foreach ($this->fetchRawContentRows($clientId, $fileIdChunk) as $row) {
                $contentByFileId[$row] = (string) $row;
            }
        }

        return $contentByFileId;
    }

    /**
     * @param Collection<int, int> $fileIds
     * @return list<int>
     */
    private function fetchRawContentRows(int $clientId, Collection $fileIds): array
    {
        return $fileIds->values()->all();
    }
}
