<?php

namespace App\Facts;

use Generator;
use Illuminate\Support\LazyCollection;

final class LazyChunks
{
    public function batches(): void
    {
        $batches = LazyCollection::make(fn (): Generator => $this->skipByKey())->chunk(100);

        foreach ($batches as $batch) {
            $skipByKey = $batch->all();
            $keys = array_keys($skipByKey);
            if ($keys === []) {
                return;
            }

            foreach ($keys as $key) {
            }
        }
    }

    /** @return Generator<string, bool, mixed, void> */
    private function skipByKey(): Generator
    {
        yield 'a' => true;
    }
}
