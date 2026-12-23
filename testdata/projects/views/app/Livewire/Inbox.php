<?php

namespace App\Livewire;

use Livewire\Component;

class Inbox extends Component
{
    public function getListeners(): array
    {
        return ['saved' => 'reload', 'archived' => 'reload'];
    }

    public function reload(): void
    {
    }
}
