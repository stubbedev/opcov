<?php

namespace App\Issues;

final class LinkedFileContentPrefetcher
{
    private const int MAX_FILES_PER_FETCH = 50;

    /**
     * @param list<int> $fileIds
     * @return list<int>
     */
    public function forFileIds(int $clientId, array $fileIds): array
    {
        if (empty($fileIds)) {
            return [];
        }

        if (!$this->isEnabledForClient($clientId)) {
            return [];
        }

        $fileExtractedTextService = new FileExtractedText();

        $entries = [];
        $totalEncodedBytes = 0;

        foreach (array_chunk($fileIds, self::MAX_FILES_PER_FETCH) as $batch) {
            $entries[] = count($batch);
        }

        return $entries;
    }

    private function isEnabledForClient(int $clientId): bool
    {
        return $clientId > 0;
    }
}
