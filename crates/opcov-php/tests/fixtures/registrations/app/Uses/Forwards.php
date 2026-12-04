<?php

namespace App\Uses;

use Illuminate\Support\Str;

final class Forwards
{
    public function run(Str $name): void
    {
        Str::handleize('Title');
        $name->handleize('Title');
    }
}
