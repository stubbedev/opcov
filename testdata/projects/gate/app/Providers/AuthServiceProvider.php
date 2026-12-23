<?php

namespace App\Providers;

use App\Auth\Audit;
use App\Models\Tag;
use App\Models\Video;
use App\Policies\ReportPolicy;
use App\Policies\TagRules;
use App\Policies\VideoRules;
use Illuminate\Contracts\Auth\Access\Gate as GateContract;
use Illuminate\Foundation\Support\Providers\AuthServiceProvider as ServiceProvider;
use Illuminate\Support\Facades\Gate;

class AuthServiceProvider extends ServiceProvider
{
    protected $policies = [
        Tag::class => TagRules::class,
    ];

    public function boot(GateContract $gate): void
    {
        Gate::policy(Video::class, VideoRules::class);
        Gate::define('export', [ReportPolicy::class, 'export']);
        Gate::define('download', 'App\Policies\ReportPolicy@download');
        Gate::define('generate', ReportPolicy::class);
        Gate::resource('reports', ReportPolicy::class);
        Gate::before([Audit::class, 'inspect']);
        $gate->after([new Audit(), 'record']);
    }
}
