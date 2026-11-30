<x-alert type="error" :message="$errors->first('email')" class="mt-4" />
<x-notice type="info">Notice body</x-notice>
<x-forms.input name="email" label="{{ __('Email') }}" :value="old('email')" required />
<x-pkg::card title="Card {{ $suffix }}">
    <x-slot name="footer" class="text-sm">Footer {{ $year }}</x-slot>
    <x-slot:header>Header</x-slot:header>
    <x-slot:sub-title class="muted">Sub</x-slot>
    Card body
</x-pkg::card>
<x-kit::button wire:click="save" ::class="{ 'active': open }">Save</x-kit::button>
<x-panel :$shorthand {{ $attributes->merge(['class' => 'p-2']) }} @class(['a', 'b' => $on])>
    Panel
</x-panel>
<x-menu x-data="{ open: false }" data-count="3" />
<x-dynamic-component :component="$componentName" class="dyn" :item="$item" />
<x-alert :type="$type" :message="$message->text()"></x-alert>
