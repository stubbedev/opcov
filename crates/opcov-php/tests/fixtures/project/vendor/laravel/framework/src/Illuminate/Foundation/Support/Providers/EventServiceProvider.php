<?php

namespace Illuminate\Foundation\Support\Providers;

use Illuminate\Support\ServiceProvider;

class EventServiceProvider extends ServiceProvider
{
    /** @var array<string, array<int, string>> */
    protected $listen = [];

    /** @var array<int, string> */
    protected $subscribe = [];

    protected static $shouldDiscoverEvents = true;

    protected static $eventDiscoveryPaths;

    public function listens()
    {
        return $this->listen;
    }

    public function shouldDiscoverEvents()
    {
        return get_class($this) === __CLASS__ && static::$shouldDiscoverEvents === true;
    }

    protected function discoverEventsWithin()
    {
        return static::$eventDiscoveryPaths ?: [$this->app->path('Listeners')];
    }

    public static function addEventDiscoveryPaths(iterable|string $paths)
    {
    }

    public static function setEventDiscoveryPaths(iterable $paths)
    {
        static::$eventDiscoveryPaths = $paths;
    }

    public static function disableEventDiscovery()
    {
        static::$shouldDiscoverEvents = false;
    }
}
