<?php

namespace App\Livewire;

use Livewire\Component;

class Ticker extends Component
{
    public function getListeners(): array
    {
        return [request('channel') => 'ping'];
    }

    public function ping(): void
    {
    }
}
