<?php

namespace App\Policies;

use App\Models\Post;
use App\Models\User;

class PostPolicy
{
    public function before(User $user, string $ability)
    {
        return null;
    }

    public function viewAny(User $user)
    {
        return true;
    }

    public function view(User $user, Post $post)
    {
        return true;
    }

    public function create(User $user)
    {
        return true;
    }

    public function update(User $user, Post $post)
    {
        return true;
    }

    public function delete(User $user, Post $post)
    {
        return true;
    }

    public function publishDraft(User $user, Post $post)
    {
        return true;
    }

    protected function owns(User $user, Post $post)
    {
        return true;
    }
}
