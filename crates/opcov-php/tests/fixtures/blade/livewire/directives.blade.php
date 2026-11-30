<div>
    <button wire:click="increment">+</button>
    <button wire:click.prevent="save(item.id, 'draft')">Save</button>
    <form wire:submit="submitForm">
        <input wire:model.live="form.email">
        <span wire:loading wire:target="save, submitForm">Saving</span>
    </form>
    <div wire:poll.5s="refreshStats" wire:init="loadData"></div>
    <div wire:show="isOpen" wire:text="$parent.count"></div>
    <button wire:click="$set('tab', 'settings')">Tab</button>
    <button wire:click="$refresh">Refresh</button>
    <div x-data="{ value: @entangle('value') }"></div>
    <div x-init="@this.call('ping')"></div>
    @persist('player')
        <audio src="/song.mp3"></audio>
    @endpersist
    @teleport('body')
        <div>modal</div>
    @endteleport
    @script
    <script>$wire.on('saved', () => alert('saved'))</script>
    @endscript
    @assets
    <script src="/chart.js"></script>
    @endassets
</div>
