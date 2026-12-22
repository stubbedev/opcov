<?php

namespace Tests;

use App\Base;
use PHPUnit\Framework\Attributes\CoversClassesThatExtendClass;
use PHPUnit\Framework\TestCase;

#[CoversClassesThatExtendClass(Base::class)]
class ExtendingTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
