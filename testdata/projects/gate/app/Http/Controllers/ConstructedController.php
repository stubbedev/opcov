<?php

namespace App\Http\Controllers;

use App\Models\Post;
use Illuminate\Routing\Controller;

class ConstructedController extends Controller
{
    public function __construct()
    {
        $this->middleware('can:view,post');
    }

    public function show(Post $post)
    {
    }
}
