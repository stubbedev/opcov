<?php

namespace Tests;

use App\Base;
use PHPUnit\Framework\Attributes\CoversClass;
use PHPUnit\Framework\Attributes\Large;
use PHPUnit\Framework\TestCase;

#[CoversClass(Base::class)]
#[Large]
class LargeTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
