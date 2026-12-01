<?php

namespace App\Providers;

use Illuminate\Support\Facades\Queue;
use Illuminate\Support\ServiceProvider;

class QueueProvider extends ServiceProvider
{
    public function boot(): void
    {
        Queue::addConnector('sqs-fifo', function () {
            return null;
        });
    }
}
