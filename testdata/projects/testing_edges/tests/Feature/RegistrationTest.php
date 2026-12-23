<?php

namespace Tests\Feature;

use Tests\TestCase;

class RegistrationTest extends TestCase
{
    public function test_every_way_routes_are_registered(): void
    {
        $this->get(route('up.check'));
        $this->get('/back/users/7');
        $this->get(route('back.users.index'));
        $this->get('/booted');
        $this->get(route('provided'));
    }
}
