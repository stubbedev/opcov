<?php

namespace Illuminate\Events;

use Closure;

function queueable(Closure $closure): QueuedClosure
{
    return new QueuedClosure($closure);
}
