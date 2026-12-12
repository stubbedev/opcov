<?php

namespace App\Files;

final class ExplicitCreate
{
    public function __construct(private readonly FilesystemService $filesystemService)
    {
    }

    public static function make(): self
    {
        return new self(new WebDavFilesystemService());
    }

    public function handle(): ?string
    {
        return $this->filesystemService->createFile('explicit');
    }
}
