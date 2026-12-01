<?php

namespace Illuminate\Support\Facades;

/**
 * @method static \Illuminate\Mail\PendingMail to(mixed $users, string|null $name = null)
 */
class Mail extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'mail.manager';
    }
}
