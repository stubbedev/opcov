<?php

namespace Tests;

use PHPUnit\Framework\Attributes\CoversDirectory;
use PHPUnit\Framework\TestCase;

#[CoversDirectory('src/Sub')]
class DirectoryTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
