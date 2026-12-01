<?php

namespace App\Jobs;

final class ImportFile
{
    public function __construct(
        public readonly int $fileId,
    ) {
    }
}
