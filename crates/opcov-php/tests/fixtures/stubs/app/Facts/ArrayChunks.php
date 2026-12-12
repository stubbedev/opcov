<?php

namespace App\Facts;

final class ArrayChunks
{
    /** @param non-empty-list<int> $ids */
    public function chunked(array $ids, int $size): void
    {
        $chunks = array_chunk($ids, 10);
        if ($chunks === []) {
            return;
        }
        $sized = array_chunk($ids, $size);
        if ($sized === []) {
            return;
        }
    }
}
