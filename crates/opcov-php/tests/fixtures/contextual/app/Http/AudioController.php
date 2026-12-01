<?php

namespace App\Http;

use App\Services\Filesystem;

class AudioController
{
    public function __construct(private readonly Filesystem $disk)
    {
    }

    public function store(): void
    {
        $this->disk->upload();
    }
}
