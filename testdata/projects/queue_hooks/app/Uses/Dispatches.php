<?php

namespace App\Uses;

use App\Events\OrderPlaced;
use App\Events\Pinged;
use App\Events\Ponged;
use App\Jobs\Handled;
use App\Jobs\Invoked;
use App\Jobs\Plain;
use App\Jobs\PlainInvoked;
use App\Jobs\Prepared;
use App\Jobs\Report;
use App\Jobs\Scheduled;
use App\Jobs\Thru;
use App\Jobs\Unique;
use App\Jobs\Unscheduled;
use App\Mail\Receipt;
use App\Queue\Piped;
use App\Queue\Single;
use App\Uses\Relay;
use Illuminate\Console\Scheduling\Schedule;

class Dispatches
{
    public function run(Schedule $schedule): void
    {
        Report::dispatch();
        new Unique();
        Invoked::dispatch();
        Handled::dispatch();
        Prepared::dispatch();
        OrderPlaced::dispatch();
        $schedule->job(Scheduled::class);
        Thru::dispatch()->onQueue('low')->through([new Single()]);
        dispatch(new Thru())->through(new Single());
        (new Relay())->through([new Piped()]);
        new Receipt();
        new Pinged();
        new Ponged();
        $schedule->job(Plain::class);
        $schedule->job(new PlainInvoked());
        new Unscheduled();
    }
}
