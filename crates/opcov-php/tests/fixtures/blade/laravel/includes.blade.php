@include('partials.header')
@include('partials.nav', ['active' => $page->slug()])
@includeIf('partials.optional', ['x' => 1])
@includeWhen($user->isAdmin(), 'partials.admin', ['user' => $user])
@includeUnless($hidden, 'partials.visible')
@includeFirst(['custom.footer', 'partials.footer'], ['year' => 2026])
@includeIsolated('partials.isolated', ['only' => true])
@each('partials.item', $items, 'item', 'partials.empty')
@each('partials.row', $rows, 'row', 'raw|<p>None</p>')
@inject('metrics', 'App\Services\MetricsService')
@inject('clock', App\Support\Clock::class)
{{ $metrics->monthlyRevenue() }}
@use('App\Models\Flight')
@use('App\Models\Flight', 'FlightModel')
@use('function App\Helpers\format_currency')
@use('const App\Constants\MAX')
@use('App\Models\{Flight, Airport}')
@json($data)
@json($data, JSON_PRETTY_PRINT)
@js($config)
<span @class(['p-4', 'font-bold' => $isActive])></span>
<span @style(['background-color: red', 'font-weight: bold' => $isActive])></span>
<form>
    @csrf
    @method('PUT')
</form>
@vite(['resources/css/app.css', 'resources/js/app.js'])
@viteReactRefresh
@lang('messages.welcome')
@lang(['key' => 'value'])
translated
@endlang
@choice('messages.apples', 10)
@dd($debug)
@dump($debug, $more)
@props(['type' => 'info', 'message'])
@aware(['color' => 'gray'])
@unset($temporary)
@component('components.legacy', ['title' => 'Legacy'])
    @slot('footer')
        Footer
    @endslot
    Body
@endcomponent
@componentFirst(['custom.alert', 'components.alert'])
    first
@endcomponentfirst
@lang
untranslated
@endlang
