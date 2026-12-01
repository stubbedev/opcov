<?php

namespace Illuminate\Contracts\Container;

interface ContextualBindingBuilder
{
    /**
     * @param  string  $abstract
     * @return $this
     */
    public function needs($abstract);

    /**
     * @param  \Closure|string|array  $implementation
     * @return $this
     */
    public function give($implementation);

    /**
     * @param  string  $tag
     * @return $this
     */
    public function giveTagged($tag);

    /**
     * @param  string  $key
     * @param  mixed  $default
     * @return $this
     */
    public function giveConfig($key, $default = null);
}
