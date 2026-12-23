<?php

namespace App\Services;

use Illuminate\Container\Attributes\Bind;

#[Bind(FileStore::class)]
interface Store
{
}
