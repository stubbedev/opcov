<?php

namespace App\Jobs;

use App\Http\Requests\StoreUser;
use Illuminate\Foundation\Bus\Dispatchable;

class Process
{
    use Dispatchable;

    public function handle(StoreUser $request): void
    {
    }
}
