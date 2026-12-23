<?php

namespace App\Http\Controllers;

use App\Models\Post;
use Illuminate\Routing\Controller;
use Illuminate\Routing\Controllers\HasMiddleware;
use Illuminate\Routing\Controllers\Middleware;

class ArticleController extends Controller implements HasMiddleware
{
    public static function middleware(): array
    {
        return [
            'auth',
            'can:update,post',
            new Middleware('can:delete,post', only: ['destroy']),
        ];
    }

    public function update(Post $post)
    {
    }

    public function destroy(Post $post)
    {
    }
}
