<?php

namespace App\Jobs;

use Illuminate\Contracts\Queue\ShouldQueue;

class Scheduled implements ShouldQueue
{
    public function handle(): void
    {
    }

    public function backoff(): int
    {
        return 10;
    }
}
