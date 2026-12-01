<?php

namespace App\Uses;

use App\Models\Comment;
use App\Models\Post;

class More
{
    public function run(Post $post, Comment $comment, array $data): void
    {
        $post->fill($data);
        Post::query()->get()->toArray();
        Comment::query()->whereBelongsTo($post)->get();
        $comment->loadMorph('post', [Post::class => ['comments']]);
        Post::factory()->hasComments(2)->create();
        Post::factory()->has(Post::factory(), 'author')->create();
    }
}
