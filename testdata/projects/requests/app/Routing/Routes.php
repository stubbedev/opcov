<?php

namespace App\Routing;

use App\Http\Requests\StoreUser;
use App\Http\Requests\UpdateUser;
use App\Http\Responses\Download;
use Illuminate\Support\Facades\Route;

class Routes
{
    public function register(): void
    {
        Route::post('/users', function (StoreUser $request) {
            return new Download();
        });
        Route::get('/download', fn () => new Download());
        app()->call(function (StoreUser $request) {
            return new Download();
        });
        collect([])->map(function (StoreUser $request) {
            return new Download();
        });
        $later = function (StoreUser $request) {
        };
        app(StoreUser::class);
        resolve(UpdateUser::class);
        app()->make(StoreUser::class);
    }
}
