<?php

namespace App\Livewire;

use App\Models\Post;
use Livewire\Attributes\Computed;
use Livewire\Attributes\On;
use Livewire\Component;

class Counter extends Component
{
    public int $count = 0;

    public Post $post;

    public function mount(): void
    {
        $this->count = 1;
    }

    public function hydrate(): void
    {
    }

    public function updatingCount(int $value): void
    {
    }

    public function increment(): void
    {
        $this->count++;
    }

    #[On('saved')]
    public function refresh(): void
    {
    }

    #[Computed]
    public function total(): int
    {
        return $this->count * 2;
    }

    public function render()
    {
        return view('livewire.counter');
    }
}
