<?php

namespace App\Support;

class Owner
{
    protected static function label(): string
    {
        return '';
    }

    public function run(Helper $helper): string
    {
        $fn = function () {
            return self::label() . static::label() . $this->name();
        };

        return $fn->bindTo($helper)();
    }
}
