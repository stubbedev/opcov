<?php

namespace App\Uses;

use App\Models\Post;

class Factories
{
    public function seed(): void
    {
        Post::factory()->drafted()->create();
    }
}
