<?php

namespace App\Uses;

use App\Models\Author;
use App\Models\Post;

class Relations
{
    public function load(Post $post, Author $author, string $relation): void
    {
        echo $post->comments;
        Post::with('comments')->get();
        Post::with(['author.posts' => fn ($query) => $query])->get();
        Post::query()->whereHas('comments')->count();
        $author->posts()->withCount('comments as total')->get();
        $post->load('author:id,name');
        $post->load($relation);
        $post->comments();
    }
}
