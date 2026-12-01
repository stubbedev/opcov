<?php

namespace Illuminate\Support\Facades;

/**
 * @method static \Illuminate\Console\Scheduling\CallbackEvent call(string|callable $callback, array $parameters = [])
 * @method static \Illuminate\Console\Scheduling\CallbackEvent command(\Symfony\Component\Console\Command\Command|string $command, array $parameters = [])
 * @method static \Illuminate\Console\Scheduling\CallbackEvent job(object|string $job, \UnitEnum|string|null $queue = null, \UnitEnum|string|null $connection = null)
 */
class Schedule extends Facade
{
    protected static function getFacadeAccessor()
    {
        return \Illuminate\Console\Scheduling\Schedule::class;
    }
}
