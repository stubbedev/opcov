<?php

namespace App\Files;

final class CreateFile
{
    public function __construct(private readonly FilesystemService $filesystemService)
    {
    }

    public static function run(): void
    {
        app(static::class)->createNewFile();
    }

    private function createNewFile(): ?string
    {
        return $this->filesystemService->createFile('new');
    }
}
