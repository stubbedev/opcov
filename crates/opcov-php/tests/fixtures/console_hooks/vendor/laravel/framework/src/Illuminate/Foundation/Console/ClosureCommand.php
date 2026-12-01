<?php

namespace Illuminate\Foundation\Console;

use Illuminate\Console\Command;

class ClosureCommand extends Command
{
    public function purpose($description)
    {
        return $this;
    }
}
