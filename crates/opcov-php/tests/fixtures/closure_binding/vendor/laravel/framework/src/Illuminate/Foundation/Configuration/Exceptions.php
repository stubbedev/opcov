<?php

namespace Illuminate\Foundation\Configuration;

use Illuminate\Foundation\Exceptions\Handler;

class Exceptions
{
    public function __construct(public Handler $handler)
    {
    }

    /**
     * @return \Illuminate\Foundation\Exceptions\Handler
     */
    public function report(callable $using)
    {
        return $this->handler->reportable($using);
    }

    /**
     * @return $this
     */
    public function render(callable $using)
    {
        $this->handler->renderable($using);

        return $this;
    }
}
