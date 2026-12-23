<?php

namespace Illuminate\Events;

use Closure;

class QueuedClosure
{
    public function __construct(public Closure $closure)
    {
    }
}
