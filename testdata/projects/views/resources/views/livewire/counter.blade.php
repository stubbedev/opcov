<div>
    <button wire:click="increment">+</button>
    <span>{{ $count }} of {{ $this->total }}</span>
    <input wire:model="count">
    <button wire:click="$dispatch('saved')">Save</button>
    {{ $post->excerpt() }}
</div>
