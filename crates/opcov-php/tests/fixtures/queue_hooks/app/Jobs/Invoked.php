<?php

namespace App\Jobs;

use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;

class Invoked implements ShouldQueue
{
    use Dispatchable;

    public function __invoke(): void
    {
    }
}

class Handled implements ShouldQueue
{
    use Dispatchable;

    public function handle(): void
    {
    }

    public function __invoke(): void
    {
    }
}
