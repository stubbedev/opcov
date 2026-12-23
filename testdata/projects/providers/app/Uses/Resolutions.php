<?php

namespace App\Uses;

use App\Facades\Listed;
use App\Services\Mailer;

final class Resolutions
{
    public function run(): void
    {
        app('listed')->listed();
        app('built')->built();
        app('configured')->configured();
        app('replaced')->replaced();
        app('replacement')->replacement();
        app('excepted')->excepted();
        app('unlisted')->unlisted();
        app('child')->child();
        app('booted')->booted();
        app('bundled')->bundled();
        app('lazy')->deferred();
        app('local.mail')->send('local');
        app(Mailer::class)->send('any');
        Listed::listed();
        app('toolkit')->deliver('discovered');
        app('kit')->put('ignored');
        app('cache')->store();
        app('files')->exists('excepted');
        app('events')->dispatch('base');
        app('events.discovery')->within('builder');
        app('aliased.kept')->aliased();
        app('aliased.changed')->aliased();
        app('aliased.hidden')->aliased();
        app('toolkit.client')->deliver('aliased');
        \Toolkit::deliver('facade');
    }
}
