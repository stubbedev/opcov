<?php

namespace App\Http\Controllers;

use App\Models\Post;
use Illuminate\Support\Facades\View;

class LegacyController
{
    public function __construct()
    {
        View::getFinder()->addLocation(base_path('runtime/views'));
        app('view')->addNamespace('legacy', base_path('legacy/views'));
    }

    public function page(Post $post)
    {
        return view('legacy::page', ['post' => $post]);
    }
}
