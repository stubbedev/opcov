<?php

namespace App\Livewire;

use Livewire\Component;

class Search extends Component
{
    public string $query = '';

    public function updatedQuery(): void
    {
        $this->dispatch('saved');
    }

    protected $listeners = ['saved' => 'reload'];

    public function reload(): void
    {
    }
}
