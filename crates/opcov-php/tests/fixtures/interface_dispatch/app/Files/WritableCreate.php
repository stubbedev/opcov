<?php

namespace App\Files;

final class WritableCreate
{
    public function __construct(private FilesystemService $filesystemService)
    {
    }

    public function handle(): ?string
    {
        return $this->filesystemService->createFile('writable');
    }
}
