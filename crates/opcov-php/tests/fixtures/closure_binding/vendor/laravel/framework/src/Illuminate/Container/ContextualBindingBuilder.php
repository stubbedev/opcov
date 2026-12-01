<?php

namespace Illuminate\Container;

use Illuminate\Contracts\Container\Container;
use Illuminate\Contracts\Container\ContextualBindingBuilder as ContextualBindingBuilderContract;

class ContextualBindingBuilder implements ContextualBindingBuilderContract
{
    public function __construct(protected Container $container, protected $concrete)
    {
    }

    public function needs($abstract)
    {
        return $this;
    }

    public function give($implementation)
    {
        return $this;
    }

    public function giveTagged($tag)
    {
        return $this;
    }

    public function giveConfig($key, $default = null)
    {
        return $this;
    }
}
