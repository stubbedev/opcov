<?php

namespace Tests;

use PHPUnit\Framework\Attributes\CoversFunction;
use PHPUnit\Framework\TestCase;

#[CoversFunction('APP\HELPER')]
class FunctionTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
