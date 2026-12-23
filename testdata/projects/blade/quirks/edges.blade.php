@if(count(array_filter($items, fn ($i) => ($i > 1))) > 0)
    nested
@endif
@if ( $spaced )
    spaced
@ELSE
    upper else
@endif
@include('partials.nav', ['links' => collect($menu)->map(fn ($l) => strtoupper($l))])
@foreach (array_map(fn ($x) => ($x * 2), $values) as $key => $value)
    {{ $key }}={{ $value }}
@endforeach
{{ "contains }} braces" }}
{!! $html !!}{{ $plain }}
@csrf <span>after csrf</span>
@else($ignored)
@php echo 1; @endphp text @php echo 2; @endphp
@verbatim {{ raw }} @endverbatim and {{ $compiled }}
@if($a) one @elseif($b) two @endif
@unless(($x))
@endunless
@isset($a['b'])
@endisset
@method ( 'DELETE' )
@string('{{ $inner }}')
@echos({{ $two }})
@rawEchos({!! $three !!})
@extensions
@comments
@statements(@csrf)
@if(str_contains($s, ')'))
    paren in string
@endif
@if($x == '(')
    open paren string
@endif
@endComponentClass
<x-alert
    type="multi"
    :message="$multiline->message()"
/>
<x-alert type='single' data-arrow="a > b" />
<x-panel title="{{ $title }} - {{ $sub }}" :count="1" data-x='{{ $y }}'>body</x-panel>
<x-panel {{ $attributes->class(['p-4']) }} />
