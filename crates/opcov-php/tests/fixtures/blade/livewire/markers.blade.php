<div>
    @if($show)
        <span>shown</span>
    @endif
    @foreach($items as $item)
        <div wire:key="item-{{ $item->id }}">{{ $item->name }}</div>
        @if($loop->first)
            @continue
        @endif
        @break($item->last)
    @endforeach
    @forelse($rows as $row)
        {{ $row }}
    @empty
        none
    @endforelse
    @admin
        admin
    @endadmin
    <x-alert type="info" wire:key="alert-{{ $id }}" />
    <script>
        if (x) { @if($inScript) skip @endif }
    </script>
    <div class="@if($inTag) active @endif">tag</div>
    @while($running)
        @break(2)
    @endwhile
</div>
