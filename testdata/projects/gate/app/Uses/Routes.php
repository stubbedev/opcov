<?php

namespace App\Uses;

use App\Http\Controllers\PostController;
use Illuminate\Support\Facades\Route;

final class Routes
{
    public function map(): void
    {
        Route::put('/posts/{post}', [PostController::class, 'update'])->can('update', 'post');
        Route::get('/posts/create', [PostController::class, 'create'])->middleware('can:create,App\Models\Post');
        Route::get('/posts', [PostController::class, 'index'])->middleware(['auth', 'can:viewAny,App\Models\Post']);
    }
}
