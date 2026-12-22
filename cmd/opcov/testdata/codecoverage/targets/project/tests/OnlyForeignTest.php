<?php

namespace Tests;

use PHPUnit\Framework\Attributes\CoversFile;
use PHPUnit\Framework\TestCase;

#[CoversFile(__FILE__)]
class OnlyForeignTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
