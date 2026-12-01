<?php

namespace Livewire;

use Livewire\Features\SupportEvents\HandlesEvents;

abstract class Component
{
    use HandlesEvents;

    public function __get($property)
    {
        return null;
    }
}
