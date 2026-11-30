<?php

namespace App\Uses;

use App\Models\Comment;
use App\Models\Post;
use App\Services\Report;

final class Scopes
{
    public function run(Post $post, Comment $comment, Report $report, $unknown): void
    {
        Post::published();
        Post::query()->published();
        Post::where('slug', 'a')->published();
        $post->published();
        $post->comments()->visible();
        Comment::visible();
        Comment::published();
        Post::live();
        Post::popular();
        Post::hidden();
        $report->monthly();
        $report->published();
        $unknown->published();
        $post->scopePublished(Post::query());
    }
}
