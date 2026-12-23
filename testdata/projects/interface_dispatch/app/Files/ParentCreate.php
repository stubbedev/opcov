<?php

namespace App\Files;

class ParentCreate
{
    public function __construct(protected readonly FilesystemService $filesystemService)
    {
    }

    public function handle(): ?string
    {
        return $this->filesystemService->createFile('parent');
    }
}
