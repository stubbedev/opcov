<?php

namespace Tests;

abstract class TestCase
{
    private string $secret = '';

    protected function signIn(): void
    {
    }

    protected static function boot(): void
    {
    }
}
