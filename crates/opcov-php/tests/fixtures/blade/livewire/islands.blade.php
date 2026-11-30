<?php

use App\Models\Report;
use App\Support\Formatter;

?>
@use('App\Models\Chart')
<div>
    {{-- @island ignored --}}
    @island(name: 'revenue', lazy: true)
        @placeholder
            Loading revenue...
        @endplaceholder
        <span>{{ $this->revenue() }}</span>
        @island
            <em>{{ $this->nested() }}</em>
        @endisland
    @endisland
    @if($after)
        after
    @endif
</div>
