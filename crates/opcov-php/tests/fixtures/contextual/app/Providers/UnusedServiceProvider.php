<?php

namespace App\Providers;

use App\Http\DraftController;
use App\Services\Filesystem;
use App\Services\MemoryFilesystem;
use Illuminate\Contracts\Container\ContextualBindingBuilder;
use Illuminate\Support\ServiceProvider;

class UnusedServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->bindFor($this->app->when(DraftController::class));
    }

    private function bindFor(ContextualBindingBuilder $builder): void
    {
        $builder->needs(Filesystem::class)->give(MemoryFilesystem::class);
    }
}
