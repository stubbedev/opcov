<?php

namespace Tests;

use App\Contract;
use PHPUnit\Framework\Attributes\CoversClassesThatImplementInterface;
use PHPUnit\Framework\TestCase;

#[CoversClassesThatImplementInterface(Contract::class)]
class ImplementingTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
