<?php

namespace App\Providers;

use App\Events\OrderPlaced;
use App\Listeners\LogOrder;
use App\Listeners\SendReceipt;
use Illuminate\Foundation\Support\Providers\EventServiceProvider;

class EventProvider extends EventServiceProvider
{
    protected $listen = [
        OrderPlaced::class => [SendReceipt::class, LogOrder::class],
    ];
}
