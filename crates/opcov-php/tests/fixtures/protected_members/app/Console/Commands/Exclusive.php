<?php

namespace App\Console\Commands;

use Illuminate\Console\Command;
use Illuminate\Contracts\Console\Isolatable;

class Exclusive extends Command implements Isolatable
{
    protected $name = 'app:exclusive';

    protected $isolated = true;

    public function handle(): int
    {
        return 0;
    }
}
