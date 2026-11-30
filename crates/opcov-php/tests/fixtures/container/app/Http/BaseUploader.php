<?php

namespace App\Http;

use App\Services\Filesystem;

class BaseUploader
{
    public function __construct(protected readonly Filesystem $disk)
    {
    }
}
