<?php

namespace App\Files;

class AnonymousCreate
{
    public function __construct(private readonly FilesystemService $filesystemService)
    {
    }

    public static function dav(): self
    {
        return new class (new WebDavFilesystemService()) extends AnonymousCreate {
        };
    }

    public function handle(): ?string
    {
        return $this->filesystemService->createFile('anonymous');
    }
}
