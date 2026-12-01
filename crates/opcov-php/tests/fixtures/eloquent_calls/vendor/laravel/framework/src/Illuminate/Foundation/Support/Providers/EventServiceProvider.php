<?php

namespace Illuminate\Foundation\Support\Providers;

class EventServiceProvider extends \Illuminate\Support\ServiceProvider
{
    /** @var array<string, string|object|array<int, string|object>> */
    protected $observers = [];
}
