<?php

namespace App\Providers;

use App\Models\Author;
use Illuminate\Support\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    public function boot(): void
    {
        Author::creating(function (Author $author): void {
        });
    }
}
