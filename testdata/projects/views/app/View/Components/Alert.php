<?php

namespace App\View\Components;

use App\Models\Post;
use Illuminate\View\Component;

class Alert extends Component
{
    public function __construct(public string $type, public Post $post)
    {
    }

    public function isUrgent(): bool
    {
        return $this->type === 'urgent';
    }

    public function render()
    {
        return view('components.alert');
    }
}
