<?php

namespace Tests;

use App\Child;
use PHPUnit\Framework\Attributes\CoversMethod;
use PHPUnit\Framework\Attributes\UsesFunction;
use PHPUnit\Framework\TestCase;

#[CoversMethod(Child::class, 'run'), UsesFunction('App\helper')]
class MethodTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
