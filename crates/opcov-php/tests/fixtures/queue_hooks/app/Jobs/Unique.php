<?php

namespace App\Jobs;

use Illuminate\Contracts\Queue\ShouldBeUnique;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;

class Unique implements ShouldQueue, ShouldBeUnique
{
    use Dispatchable;

    public function handle(): void
    {
    }

    public function uniqueId(): string
    {
        return 'id';
    }

    public function uniqueFor(): int
    {
        return 60;
    }

    public function uniqueVia(): mixed
    {
        return null;
    }
}
