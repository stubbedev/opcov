<?php

namespace App\Jobs;

use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;

class ShipOrder implements ShouldQueue
{
    use Dispatchable;
    use Queueable;

    public $connection = 'fifo';

    public function handle(): void
    {
    }
}
