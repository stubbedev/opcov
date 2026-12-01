<?php

namespace App\Uses;

use App\Models\Post;

final class Noise
{
    public function run($thing, $value, Post $post): void
    {
        $thing->check($value);
        $thing->any($value);
        $thing->check('export');
        $thing->allows($value, $post);
    }
}
