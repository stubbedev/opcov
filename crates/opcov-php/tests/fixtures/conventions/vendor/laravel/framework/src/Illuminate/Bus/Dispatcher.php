<?php

namespace Illuminate\Bus;

class Dispatcher
{
    /**
     * @param  array  $pipes
     * @return $this
     */
    public function pipeThrough(array $pipes)
    {
        return $this;
    }

    /**
     * @param  array  $map
     * @return $this
     */
    public function map(array $map)
    {
        return $this;
    }
}
