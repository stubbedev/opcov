<?php

namespace App\Uses;

use App\Models\Comment;
use App\Models\Post;

final class Shadowed
{
    public function run(Post $post): void
    {
        Post::where('slug', 'a');
        Post::query()->where('slug', 'a');
        $post->featured();
        Post::featured();
        Post::query()->featured();
        $post->archived();
        Post::archived();
        Post::trending();
        $post->trending();
        Post::query()->trending();
        $post->throughComments();
        Post::query()->throughComments();
        $post->increment();
        $post->comments()->get();
        Comment::query()->get();
        Comment::get();
    }
}
