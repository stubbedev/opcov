<?php

namespace Tests\Feature;

use Illuminate\Foundation\Testing\TestCase;

class CommandsTest extends TestCase
{
    public function test_lifecycle(): void
    {
        $this->artisan('app:lifecycle', ['user' => 1]);
        $this->artisan('app:plain');
    }
}
