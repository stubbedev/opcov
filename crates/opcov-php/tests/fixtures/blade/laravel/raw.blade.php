@verbatim
    <div>{{ $notCompiled }} @if($nope)</div>
@endverbatim
@php
    $counter = 1;
    $items = collect([1, 2, 3])->map(fn ($i) => $i * 2);
@endphp
@php($inline = $service->compute())
@@if($escaped)
@@include('escaped')
<?php echo $existing->method(); ?>
After <?= $short ?> echo
{{ $counter }}
