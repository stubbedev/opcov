<?php

namespace Illuminate\Foundation\Console;

use Closure;
use Illuminate\Console\Command;

class ClosureCommand extends Command
{
    /**
     * @var \Closure
     */
    protected $callback;

    public function __construct($signature, Closure $callback)
    {
        $this->callback = $callback;
        $this->signature = $signature;
    }

    /**
     * @return int
     */
    public function handle()
    {
        return (int) $this->callback->bindTo($this, $this)();
    }
}
