<?php

namespace Tests;

use PHPUnit\Framework\Attributes\CoversFile;
use PHPUnit\Framework\TestCase;

#[CoversFile(__DIR__ . '/../src/functions.php')]
class FileTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
