<?php

namespace App\Assembly;

final class Maker
{
    public function make()
    {
        return (new Parts())->part();
    }
}
