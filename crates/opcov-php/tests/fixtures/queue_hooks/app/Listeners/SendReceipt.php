<?php

namespace App\Listeners;

use App\Events\OrderPlaced;
use App\Queue\Throttle;
use DateTime;
use Illuminate\Contracts\Queue\ShouldQueue;

class SendReceipt implements ShouldQueue
{
    public function handle(OrderPlaced $event): void
    {
    }

    public function shouldQueue(OrderPlaced $event): bool
    {
        return true;
    }

    public function viaQueue(): string
    {
        return 'mail';
    }

    public function middleware(OrderPlaced $event): array
    {
        return [new Throttle()];
    }

    public function retryUntil(OrderPlaced $event): DateTime
    {
        return new DateTime();
    }

    public function failed(OrderPlaced $event, \Throwable $exception): void
    {
    }

    public function uniqueId(OrderPlaced $event): string
    {
        return 'not-unique';
    }
}

class LogOrder
{
    public function handle(OrderPlaced $event): void
    {
    }

    public function viaQueue(): string
    {
        return 'sync';
    }
}
