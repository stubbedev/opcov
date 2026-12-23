<h1>{{ $title }}</h1>
<p>{!! $body !!}</p>
<p>{{{ $legacy }}}</p>
<p>@{{ $client }}</p>
<p>@{!! $clientRaw !!}</p>
{{-- a comment with {{ $hidden }} --}}
{{ $user->name() }}
{{ $user->profile()->avatar(); }}
{{
    $multi
        ->line()
}}
<span>{{ $a }}</span>{{ $b }}
Text with email@example.com and {{ $c ?? 'default' }}
{!! json_encode(['a' => 1]) !!}
