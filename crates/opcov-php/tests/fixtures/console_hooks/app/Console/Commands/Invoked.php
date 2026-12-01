<?php

namespace App\Console\Commands;

use Illuminate\Console\Command;

class Invoked extends Command
{
    protected $signature = 'app:invoked';

    public function __invoke(): int
    {
        return 0;
    }
}
