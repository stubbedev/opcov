<?php

namespace App\Uses;

use Database\Factories\UserFactory;

class Seeds
{
    public function run(UserFactory $factory): void
    {
        $factory->state(function (array $attributes) {
            return $this->definition();
        });
    }
}
