<?php

namespace Tests;

use PHPUnit\Framework\Attributes\CoversNothing;
use PHPUnit\Framework\TestCase;

#[CoversNothing]
class NothingTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
