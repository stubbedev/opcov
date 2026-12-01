<?php

namespace Illuminate\Foundation\Support\Providers;

use Illuminate\Foundation\Events\DiscoverEvents;
use Illuminate\Support\ServiceProvider;

class EventServiceProvider extends ServiceProvider
{
    /**
     * @var array<class-string, array<int, class-string>>
     */
    protected $listen = [];

    public function register()
    {
        $this->app->singleton('events.discovery', function () {
            return new DiscoverEvents();
        });
    }

    /**
     * @return array<class-string, array<int, class-string>>
     */
    public function listens()
    {
        return $this->listen;
    }
}
