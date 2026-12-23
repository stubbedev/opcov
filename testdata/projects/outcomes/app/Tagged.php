<?php

namespace App;

/**
 * @method static CleanType run()
 */
final class Tagged
{
    public static function __callStatic(string $name, array $arguments): mixed
    {
        return CleanType::ADMIN;
    }

    public function status(): string
    {
        return match (self::run()) {
            CleanType::ADMIN, CleanType::NORMAL, CleanType::SHARED => 'clean',
        };
    }
}
