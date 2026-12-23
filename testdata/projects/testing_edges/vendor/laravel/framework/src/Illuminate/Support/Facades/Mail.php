<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void fake(array|string $mailablesToFake = [])
 * @method static void assertSent(string|\Closure $mailable, callable|array|string|int|null $callback = null)
 */
class Mail extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'mail.manager';
    }
}
