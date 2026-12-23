<?php

namespace App\Uses;

use App\Models\Post;
use App\Models\Visit;

class Prunes
{
    public function run(Post $post, Visit $visit): void
    {
        $post->pruneAll();
        $visit->pruneAll();
        $post->prune();
    }
}
