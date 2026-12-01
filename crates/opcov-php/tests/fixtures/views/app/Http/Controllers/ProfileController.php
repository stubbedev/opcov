<?php

namespace App\Http\Controllers;

use App\Models\Post;

class ProfileController
{
    public function show(Post $post)
    {
        return view('profile', ['post' => $post, 'amount' => 3.5]);
    }

    public function preview(Post $post)
    {
        return view('preview')->with('post', $post);
    }

    public function cart()
    {
        return view('shop::cart');
    }
}
