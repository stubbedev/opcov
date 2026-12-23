<?php

namespace App\Uses;

use App\Exceptions\CardDeclined;
use App\Exceptions\QuotaExceeded;
use App\Services\Lazy;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Illuminate\Support\Stringable;

class Calls
{
    public function macros(Collection $items, Stringable $text): void
    {
        Str::handleize('Title');
        $items->evens();
        Str::slugish('Title');
        $text->handleize();
        Str::lower('Title');
    }

    public function drivers(): void
    {
        Storage::disk('backups');
        Storage::disk('local');
        Storage::put('file', 'contents');
        Log::channel('graylog');
        Log::channel('custom');
        Log::info('message');
        Auth::guard('api');
        Auth::user();
    }

    public function resolves(): Lazy
    {
        return app(Lazy::class);
    }

    public function throws(): void
    {
        throw new CardDeclined();
    }

    public function exceeds(): void
    {
        throw new QuotaExceeded();
    }

    public function forwarded(\Illuminate\Http\Request $request, \Carbon\CarbonImmutable $date): void
    {
        \Illuminate\Support\Facades\Request::tenant();
        $request->tenant();
        $request->path();
        \App\Models\User::whereActive();
        \App\Models\User::query()->whereActive();
        \App\Models\User::query()->explainPlan();
        $date->quarterName();
    }

    public function reports(\App\Support\ReportManager $reports): void
    {
        $reports->driver('pdf');
        $reports->driver('csv');
        $reports->render();
        $reports->getDefaultDriver();
    }

    public function caches(): void
    {
        \Illuminate\Support\Facades\Cache::get('key');
        \Illuminate\Support\Facades\Cache::store('file');
    }

    public function connections(\App\Support\ChannelPool $pool): void
    {
        \Illuminate\Support\Facades\DB::connection('warehouse');
        \Illuminate\Support\Facades\DB::connection('analytics');
        \Illuminate\Support\Facades\DB::connection('mysql');
        \Illuminate\Support\Facades\DB::table('users');
        \Illuminate\Support\Facades\Redis::connection('cache');
        $pool->instance('primary');
        $pool->instance('backup');
        $pool->publish();
        \Illuminate\Support\Facades\Storage::cloud();
        \App\Jobs\ShipOrder::dispatch();
        \App\Jobs\SendInvoice::dispatch();
        \App\Jobs\SendInvoice::dispatch()->onConnection('fifo');
        new \App\Events\CachesWarmed();
    }

    public function reroutes(\App\Jobs\ShipOrder $job): void
    {
        \App\Jobs\ShipOrder::onConnection('fifo');
        $job->onConnection('fifo');
    }
}
