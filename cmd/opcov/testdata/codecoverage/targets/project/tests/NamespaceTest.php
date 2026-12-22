<?php

namespace Tests;

use PHPUnit\Framework\Attributes\CoversNamespace;
use PHPUnit\Framework\TestCase;

#[CoversNamespace('App\Sub')]
class NamespaceTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
