<?php

namespace App\Jobs;

use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;

class Thru implements ShouldQueue
{
    use Dispatchable;
    use Queueable;

    public function handle(): void
    {
    }
}
