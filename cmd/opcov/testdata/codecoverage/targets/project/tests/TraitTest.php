<?php

namespace Tests;

use App\Greets;
use PHPUnit\Framework\Attributes\CoversTrait;
use PHPUnit\Framework\TestCase;

#[CoversTrait(Greets::class)]
class TraitTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
