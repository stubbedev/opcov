<div class="alert-{{ $type }}">
    @if ($isUrgent())
        {{ $post->excerpt() }}
    @endif
    {{ $slot }}
</div>
