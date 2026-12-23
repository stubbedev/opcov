<?php

namespace Acme\Toolkit;

use Illuminate\Support\ServiceProvider;

abstract class ToolkitBase extends ServiceProvider
{
    /**
     * @var string
     */
    public static $abstract = 'toolkit.client';
}
