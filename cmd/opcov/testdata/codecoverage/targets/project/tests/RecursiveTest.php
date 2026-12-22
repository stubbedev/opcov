<?php

namespace Tests;

use PHPUnit\Framework\Attributes\CoversDirectoryRecursively;
use PHPUnit\Framework\TestCase;

#[CoversDirectoryRecursively(__DIR__ . DIRECTORY_SEPARATOR . '../src')]
class RecursiveTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
