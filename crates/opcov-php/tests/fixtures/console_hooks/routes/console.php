<?php

use App\Console\Commands\Invoked;
use App\Jobs\Nightly;
use App\Services\Report;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\Schedule;

Artisan::command('report', function () {
    (new Report())->run();
})->purpose('Run the report');

Schedule::call(fn () => (new Report())->stats())->daily();
Schedule::job(Nightly::class)->daily();
Schedule::command('model:prune')->daily();
Schedule::command(Invoked::class)->daily();
