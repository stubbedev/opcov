<?php

namespace App\Http\Controllers;

use App\Models\Post;
use Illuminate\Foundation\Auth\Access\AuthorizesRequests;
use Illuminate\Routing\Controller;

class RenamedController extends Controller
{
    use AuthorizesRequests;

    public function __construct()
    {
        $this->authorizeResource(Post::class);
    }

    public function publish(Post $post)
    {
        $this->authorize($post);
    }

    protected function resourceAbilityMap()
    {
        return [
            'publish' => 'publishDraft',
        ];
    }
}
