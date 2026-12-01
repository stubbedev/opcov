<?php

namespace Illuminate\Foundation\Testing;

use PHPUnit\Framework\TestCase as BaseTestCase;

abstract class TestCase extends BaseTestCase
{
    use Concerns\InteractsWithContainer,
        Concerns\MakesHttpRequests;

    protected function setUp(): void
    {
    }
}
