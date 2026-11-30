<p>@datetime($post->publishedAt())</p>
@admin
    admin only
@elseadmin($other)
    other
@endadmin
@unlessadmin
    not admin
@endadmin
@box(['title' => $title])
    boxed
@endbox
@card(['title' => $card->title()])
@card
@unknownDirective($foo)
<button @click="open = !open">Toggle</button>
<style>@media (max-width: 600px) { .a { color: red; } }</style>
@php
@endphp
