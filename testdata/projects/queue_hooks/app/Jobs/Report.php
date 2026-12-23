<?php

namespace App\Jobs;

use App\Queue\Built;
use App\Queue\Gated;
use App\Queue\Limit;
use App\Queue\Overlap;
use App\Queue\Throttle;
use DateTime;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;

class Report implements ShouldQueue
{
    use Dispatchable;

    public function handle(): void
    {
    }

    public function middleware(): array
    {
        $unused = function () {
            return [new \App\Queue\Unlisted()];
        };

        return [new Throttle(), (new Overlap())->expireAfter(60), Limit::class, Gated::open(), Built::make()];
    }

    public function displayName(): string
    {
        return 'report';
    }

    public function tries(): int
    {
        return 3;
    }

    public function backoff(): array
    {
        return [1, 5];
    }

    public function retryUntil(): DateTime
    {
        return new DateTime();
    }

    public function tags(): array
    {
        return ['report'];
    }

    public function uniqueId(): string
    {
        return 'not-unique';
    }

    public function summary(): string
    {
        return '';
    }
}
