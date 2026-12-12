<?php

namespace App\Files;

class ForwardedCreate
{
    public function __construct(protected readonly FilesystemService $filesystemService)
    {
    }

    public function handle(): ?string
    {
        return $this->filesystemService->createFile('forwarded');
    }
}
