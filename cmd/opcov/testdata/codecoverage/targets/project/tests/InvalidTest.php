<?php

namespace Tests;

use App\Child;
use PHPUnit\Framework\Attributes\CoversClass;
use PHPUnit\Framework\Attributes\CoversMethod;
use PHPUnit\Framework\Attributes\UsesFunction;
use PHPUnit\Framework\TestCase;

#[CoversClass('App\Missing')]
#[CoversMethod(Child::class, 'absent')]
#[UsesFunction('nowhere')]
class InvalidTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
