<?php

namespace Tests;

use App\Child;
use PHPUnit\Framework\Attributes\CoversClass;
use PHPUnit\Framework\Attributes\CoversDirectory;
use PHPUnit\Framework\Attributes\CoversFile;
use PHPUnit\Framework\Attributes\UsesDirectoryRecursively;
use PHPUnit\Framework\TestCase;

#[CoversFile(__FILE__)]
#[CoversDirectory(__DIR__)]
#[CoversClass(Child::class)]
#[UsesDirectoryRecursively('src/absent')]
class ForeignTest extends TestCase
{
    public function testIt(): void
    {
        self::assertTrue(true);
    }
}
