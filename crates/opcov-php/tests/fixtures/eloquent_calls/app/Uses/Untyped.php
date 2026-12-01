<?php

namespace App\Uses;

use App\Models\Comment;

class Untyped
{
    public function read(Comment $comment): void
    {
        echo $comment->editor;
        Comment::with('editor.posts')->get();
        $comment->editor->posts();
        echo $comment->editor->posts;
    }
}
