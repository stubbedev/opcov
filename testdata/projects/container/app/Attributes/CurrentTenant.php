<?php

namespace App\Attributes;

use Attribute;
use Illuminate\Contracts\Container\Container;
use Illuminate\Contracts\Container\ContextualAttribute;

#[Attribute(Attribute::TARGET_PARAMETER)]
final class CurrentTenant implements ContextualAttribute
{
    public static function resolve(self $attribute, Container $container)
    {
        return $container->make('tenant');
    }
}
