<?php

namespace Tests;

use App\Unloaded;
use PHPUnit\Framework\Attributes\CoversClass;
use PHPUnit\Framework\TestCase;

#[CoversClass(Unloaded::class)]
class UnloadedTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
