<?php

namespace App\Jobs;

use Illuminate\Contracts\Queue\PreparesForDispatch;
use Illuminate\Foundation\Bus\Dispatchable;

class Prepared implements PreparesForDispatch
{
    use Dispatchable;

    public function handle(): void
    {
    }

    public function prepareForDispatch(): ?bool
    {
        return true;
    }
}
