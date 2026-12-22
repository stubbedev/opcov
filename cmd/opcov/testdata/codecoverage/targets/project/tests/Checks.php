<?php

namespace Tests;

use PHPUnit\Framework\Attributes\CoversNothing;

trait Checks
{
    #[CoversNothing]
    public function checks(): void
    {
        self::assertTrue(true);
    }

    public function testShared(): void
    {
        self::assertTrue(true);
    }
}
