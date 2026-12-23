@extends('layouts.app')
@section('title', 'Page Title')
@section('sidebar')
    @parent
    <p>Appended</p>
@show
@section('content')
    content
@endsection
@section('extra')
    extra
@stop
@section('more')
    more
@append
@section('replace')
    replaced
@overwrite
@yield('footer', 'Default footer')
@push('scripts')
    <script src="/a.js"></script>
@endpush
@prepend('scripts')
    <script src="/b.js"></script>
@endprepend
@pushOnce('styles', 'theme')
    <link href="/theme.css">
@endPushOnce
@prependOnce('styles', 'reset')
    <link href="/reset.css">
@endPrependOnce
@stack('scripts')
@fragment('user-list')
    list
@endfragment
@extendsFirst(['custom.layout', 'layouts.app'])
