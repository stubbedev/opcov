<?php

namespace App\Observers;

use App\Models\Comment;

class CommentObserver
{
    public function created(Comment $comment): void
    {
    }

    public function retrieved(Comment $comment): void
    {
    }
}
