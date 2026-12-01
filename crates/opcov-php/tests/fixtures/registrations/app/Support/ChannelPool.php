<?php

namespace App\Support;

use Illuminate\Support\MultipleInstanceManager;

class ChannelPool extends MultipleInstanceManager
{
    public function getDefaultInstance()
    {
        return $this->app['config']['pools.default'];
    }

    public function getInstanceConfig($name)
    {
        return $this->app['config']->get('pools.instances.'.$name);
    }
}
