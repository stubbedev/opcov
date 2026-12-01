<?php

namespace App\Uses;

use App\Models\Author;
use App\Models\Comment;
use App\Models\Post;

class Lifecycle
{
    public function run(Comment $comment, Author $author): void
    {
        new Post();
        Post::query()->where('id', 1);
        Comment::query()->first();
        $comment->save();
        Author::create([]);
        echo $author->posts;
        Post::query()->count();
    }
}
