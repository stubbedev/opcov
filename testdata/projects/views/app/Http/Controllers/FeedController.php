<?php

namespace App\Http\Controllers;

use App\Models\Post;

class FeedController
{
    /**
     * @param list<Post> $posts
     */
    public function index(array $posts)
    {
        return view('feed', ['posts' => $posts]);
    }
}
