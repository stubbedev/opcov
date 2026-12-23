@extends('layouts.app')

@section('content')
    <h1>{{ $post->title() }}</h1>
    <x-alert type="info" :post="$post" />
    <x-button>Save</x-button>
    @money($amount)
    @include('partials.footer')
    <livewire:counter />
    @livewire($widget)
    @include('partials.post')
    <x-byline :post="$post" />
@endsection
