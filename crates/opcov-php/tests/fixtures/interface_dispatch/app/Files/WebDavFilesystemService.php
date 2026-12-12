<?php

namespace App\Files;

class WebDavFilesystemService extends FilesystemService
{
    public function createFile(string $name): ?string
    {
        return 'dav:' . $name;
    }

    public static function mounted(): ?string
    {
        return app(self::class)->createFile('mounted');
    }
}
