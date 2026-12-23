<?php

namespace App\Support;

class StrMixin
{
    public function slugish()
    {
        return function (string $value): string {
            return $value;
        };
    }

    private function hidden()
    {
        return null;
    }
}
