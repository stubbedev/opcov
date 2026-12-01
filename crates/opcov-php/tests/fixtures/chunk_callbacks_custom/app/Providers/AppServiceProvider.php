<?php

namespace App\Providers;

use Illuminate\Database\Eloquent\Relations\Relation;

final class AppServiceProvider
{
    public function boot(): void
    {
        Relation::macro('chunkById', function (int $count, callable $callback): bool {
            return $callback(collect([]), 1) !== false;
        });
    }
}
