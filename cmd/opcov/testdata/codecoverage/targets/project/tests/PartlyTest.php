<?php

namespace Tests;

use App\Base;
use PHPUnit\Framework\Attributes\CoversClass;
use PHPUnit\Framework\Attributes\CoversNothing;
use PHPUnit\Framework\TestCase;

#[CoversClass(Base::class)]
class PartlyTest extends TestCase
{
    use Checks {
        checks as testAliased;
    }

    #[CoversNothing]
    public function testNothing(): void
    {
        self::assertTrue(true);
    }

    public function testWith(int $value): void
    {
        self::assertSame(1, $value);
    }
}
