<?php

namespace App\Console;

use App\Http\Requests\UpdateUser;
use Illuminate\Console\Command;

class Sync extends Command
{
    public function handle(UpdateUser $request): void
    {
    }
}
