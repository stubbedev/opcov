<?php

use App\Models\Post;
use Livewire\Component;

new class extends Component {
    public Post $post;

    public function vote(): void
    {
        $this->post->title();
    }
};
?>

<div>
    <button wire:click="vote">{{ $post->title() }}</button>
</div>
