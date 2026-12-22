<?php

namespace Tests;

use App\Base;
use PHPUnit\Framework\Attributes\CoversClass;
use PHPUnit\Framework\Attributes\Medium;
use PHPUnit\Framework\Attributes\Small;
use PHPUnit\Framework\TestCase;

#[CoversClass(Base::class)]
#[Small]
#[Medium]
class SmallTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
