<?php

namespace App\Policies\Blog;

class ArticlePolicy
{
    public function view($user, $article)
    {
        return true;
    }
}
