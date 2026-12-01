<?php

namespace Livewire\Attributes;

#[\Attribute(\Attribute::TARGET_METHOD | \Attribute::IS_REPEATABLE)]
class On
{
    public function __construct(public $event)
    {
    }
}
