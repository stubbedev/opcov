<?php

namespace App\Http\Controllers;

use App\Models\Post;
use Illuminate\Foundation\Auth\Access\AuthorizesRequests;
use Illuminate\Routing\Controller;

class PostController extends Controller
{
    use AuthorizesRequests;

    public function show(Post $post)
    {
        $this->authorize($post);
    }

    public function store()
    {
        $this->authorize('create', Post::class);
    }

    public function edit(Post $post)
    {
        $this->authorize($post);
    }
}
