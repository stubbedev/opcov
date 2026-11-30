<div>
    <livewire:counter :count="$start" label="Clicks" wire:key="counter-main" />
    <livewire:todo-list :items="$items" key="list-{{ $listId }}">
        <livewire:slot name="header">Todos</livewire:slot>
        Default slot content
    </livewire:todo-list>
    @livewire('stats-panel', ['range' => $range], key($range))
    @livewire($dynamicName, ['a' => 1])
    <livewire:dynamic-component :is="$widget" :config="$config" />
    <livewire:styles />
    <livewire:scripts />
    @livewireStyles
    @livewireScripts
    @livewireScriptConfig
    <livewire:admin.users-table />
</div>
