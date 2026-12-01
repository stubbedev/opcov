<?php

namespace App\Providers;

use App\Http\ArchiveController;
use App\Http\AudioController;
use App\Http\PhotoController;
use App\Http\VideoController;
use App\Services\Filesystem;
use App\Services\FtpFilesystem;
use App\Services\LocalFilesystem;
use App\Services\S3Filesystem;
use Illuminate\Contracts\Container\ContextualBindingBuilder;
use Illuminate\Support\ServiceProvider;

class StorageServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->bindFor($this->app->when(PhotoController::class));
        $this->whenFor(VideoController::class)->needs(Filesystem::class)->give(LocalFilesystem::class);
        $builder = $this->app->when(AudioController::class)->needs(Filesystem::class);
        $this->giveFtp($builder);
        if ($this->app->runningInConsole()) {
            $this->forwardTo($this->app->when(ArchiveController::class));
        }
    }

    private function bindFor(ContextualBindingBuilder $builder): void
    {
        $builder->needs(Filesystem::class)->give(S3Filesystem::class);
    }

    private function whenFor(string $consumer): ContextualBindingBuilder
    {
        return $this->app->when($consumer);
    }

    private function giveFtp(ContextualBindingBuilder $builder): void
    {
        $builder->give(FtpFilesystem::class);
    }

    private function forwardTo(ContextualBindingBuilder $builder): void
    {
        $this->bindFor($builder);
    }
}
