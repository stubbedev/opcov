<?php

namespace Illuminate\Pipeline;

use Closure;

class Pipeline
{
    /**
     * @param  mixed  $passable
     * @return $this
     */
    public function send($passable)
    {
        return $this;
    }

    /**
     * @param  array|mixed  $pipes
     * @return $this
     */
    public function through($pipes)
    {
        return $this;
    }

    /**
     * @param  array|mixed  $pipes
     * @return $this
     */
    public function pipe($pipes)
    {
        return $this;
    }

    /**
     * @param  string  $method
     * @return $this
     */
    public function via($method)
    {
        return $this;
    }

    /**
     * @param  \Closure  $destination
     * @return mixed
     */
    public function then(Closure $destination)
    {
        return null;
    }
}
