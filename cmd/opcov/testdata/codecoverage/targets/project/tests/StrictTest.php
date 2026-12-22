<?php

namespace Tests;

use App\Base;
use PHPUnit\Framework\Attributes\CoversClass;
use PHPUnit\Framework\TestCase;

#[CoversClass(Base::class)]
class StrictTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
