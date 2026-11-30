<?php

namespace App\Services;

use Illuminate\Container\Attributes\Bind;

#[Bind(SyncQueue::class)]
#[Bind(RedisQueue::class, environments: ['production'])]
interface Queue
{
}
