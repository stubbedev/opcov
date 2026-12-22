<?php

namespace Tests;

use App\Base;
use App\Child;
use PHPUnit\Framework\Attributes\CoversClass;
use PHPUnit\Framework\Attributes\UsesClass;
use PHPUnit\Framework\Attributes\UsesFunction;
use PHPUnit\Framework\TestCase;

#[CoversClass(Child::class)]
#[UsesClass(className: Base::class)]
#[UsesFunction('App\helper')]
class AChildTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
