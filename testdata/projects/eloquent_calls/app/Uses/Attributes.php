<?php

namespace App\Uses;

use App\Models\Post;

class Attributes
{
    public function access(Post $post): void
    {
        echo $post->title;
        $post->title = 'renamed';
        echo $post->summary;
        echo $post->price;
        $post->price = 3;
        $post->fill(['title' => 'filled']);
        Post::create(['first_title' => 'created', 'price' => 2]);
        $post->setAttribute('title', 'set');
        unset($post->title);
    }

    public function serialize(Post $post): void
    {
        $post->toArray();
        echo json_encode($post);
        $post->only('title');
    }
}
