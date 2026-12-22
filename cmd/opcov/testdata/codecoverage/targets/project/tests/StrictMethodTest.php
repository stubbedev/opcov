<?php

namespace Tests;

use App\Base;
use App\Child;
use PHPUnit\Framework\Attributes\CoversClass;
use PHPUnit\Framework\Attributes\UsesMethod;
use PHPUnit\Framework\TestCase;

#[CoversClass(Base::class)]
#[UsesMethod(Child::class, 'idle')]
class StrictMethodTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
