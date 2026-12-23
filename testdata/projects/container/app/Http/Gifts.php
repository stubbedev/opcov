<?php

namespace App\Http;

use App\Services\Filesystem;
use App\Services\S3Filesystem;
use Illuminate\Container\Attributes\Give;

class Gifts
{
    public function __construct(#[Give(S3Filesystem::class)] private readonly Filesystem $disk)
    {
    }

    public function store(): void
    {
        $this->disk->upload();
    }
}
