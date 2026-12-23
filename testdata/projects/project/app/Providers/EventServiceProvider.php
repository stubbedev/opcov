<?php

namespace App\Providers;

use App\Listeners\CommentSubscriber;
use App\Listeners\PostSubscriber;
use Illuminate\Foundation\Support\Providers\EventServiceProvider as ServiceProvider;

class EventServiceProvider extends ServiceProvider
{
    /** @var array<int, class-string> */
    protected $subscribe = [
        PostSubscriber::class,
        CommentSubscriber::class,
    ];
}
