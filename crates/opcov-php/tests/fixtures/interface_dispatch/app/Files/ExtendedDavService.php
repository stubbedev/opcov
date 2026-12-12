<?php

namespace App\Files;

class ExtendedDavService extends ExtendedService
{
    public function createFile(string $name): ?string
    {
        return 'extended:' . $name;
    }
}
