<?php

namespace Livewire\Attributes;

#[\Attribute]
class Computed
{
    public function __construct(public $persist = false)
    {
    }
}
