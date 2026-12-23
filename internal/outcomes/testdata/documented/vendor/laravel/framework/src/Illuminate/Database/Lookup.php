<?php

namespace Illuminate\Database;

final class Lookup
{
    /**
     * @param  string|null  $key
     * @return ($key is null ? null : string)
     */
    public static function find($key)
    {
        return null;
    }

    /**
     * @param  string|null  $key
     * @return ($key is null ? null : \Illuminate\Database\Lookup)
     */
    public static function nested($key)
    {
        return null;
    }

    /**
     * @param  string|null  $key
     * @return string
     */
    public static function named($key)
    {
        return (string) $key;
    }

    /**
     * @param  string|null  $message
     * @return never
     */
    public static function halt($message)
    {
        throw new \RuntimeException((string) $message);
    }
}
