<?php

namespace App\Policies;

class CommentRules
{
    public function update($user, $comment)
    {
        return true;
    }
}
