<?php

namespace App;

/**
 * @method static CleanType run()
 */
final class Claims
{
    public static function run(): Suit
    {
        return Suit::Hearts;
    }

    public function status(): string
    {
        return match (self::run()) {
            CleanType::ADMIN, CleanType::NORMAL, CleanType::SHARED => 'clean',
        };
    }
}
