<?php

namespace App\Uses;

use App\Queue\Held;
use Illuminate\Foundation\Bus\PendingDispatch;

final class HeldThrough
{
    public function run(PendingDispatch $pending, $anything): void
    {
        $pending->through([new Held()]);
        $anything->through([new Held()]);
        $anything::through([new Held()]);
    }
}
