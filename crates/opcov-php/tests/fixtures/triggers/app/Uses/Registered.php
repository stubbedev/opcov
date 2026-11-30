<?php

namespace App\Uses;

use App\Models\Comment;
use App\Models\Post;
use App\Models\Tag;

final class Registered
{
    public function run(Post $post, Tag $tag): void
    {
        Post::recent();
        Post::query()->recent();
        $post->comments()->pinned();
        Comment::pinned();
        Comment::query()->pinned();
        $post->author();
        Post::author();
        Post::query()->author();
        Post::query()->mixed();
        Post::query()->drafted();
        $tag->ranked();
        Tag::query()->ranked();
        $post->incrementEach(['views' => 1]);
        Post::secret();
        $post->secret();
    }
}
