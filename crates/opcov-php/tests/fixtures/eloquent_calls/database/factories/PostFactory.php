<?php

namespace Database\Factories;

use App\Models\Post;
use Illuminate\Database\Eloquent\Factories\Factory;

/** @extends Factory<Post> */
class PostFactory extends Factory
{
    protected $model = Post::class;

    public function definition()
    {
        return [];
    }

    public function configure()
    {
        return $this;
    }

    /** @return static */
    public function drafted()
    {
        return $this;
    }
}
