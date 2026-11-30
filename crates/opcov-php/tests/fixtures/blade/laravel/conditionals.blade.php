@if($user->isAdmin())
    admin
@elseif($user->isEditor())
    editor
@else
    guest
@endif
@IF($upper)
upper
@ENDIF
@unless($user->banned())
    allowed
@endunless
@isset($records)
    {{ count($records) }}
@endisset
@empty($records)
    none
@endempty
@auth
    authed
@elseauth('admin')
    admin guard
@endauth
@guest('api')
    api guest
@endguest
@env(['local', 'staging'])
    local
@endenv
@production
    prod
@endproduction
@hasSection('sidebar')
    <div>@yield('sidebar')</div>
@endif
@sectionMissing('nav')
    no nav
@endif
@hasstack('scripts')
    has scripts
@endif
@switch($type)
    @case(1)
        one
        @break
    @case(2)
        two
        @break
    @default
        other
@endswitch
@once('assets')
    once
@endonce
<input type="checkbox" @checked($active) @disabled($locked) @required($must) @readonly($ro) @selected($sel)>
@pushIf($condition, 'scripts')
    pushed
@elsePushIf($other, 'styles')
    other
@elsePush('footer')
    footer
@endPushIf
@bool($flag)
@can('update', $post)
    can update
@elsecan('view', $post)
    can view
@endcan
@cannot('delete', $post)
    cannot delete
@elsecannot('archive', $post)
    cannot archive
@endcannot
@canany(['edit', 'publish'], $post)
    any
@elsecanany(['read'], $post)
    read
@endcanany
@session('status')
    {{ $value }}
@endsession
@context('tenant')
    {{ $value }}
@endcontext
@error('email', 'login')
    {{ $message }}
@enderror
