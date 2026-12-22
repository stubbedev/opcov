<?php

namespace Tests;

use App\Job;
use App\Retries;
use PHPUnit\Framework\Attributes\CoversFunction;
use PHPUnit\Framework\Attributes\CoversTrait;
use PHPUnit\Framework\TestCase;

use function App\pick;

#[CoversTrait(Retries::class)]
final class RetriesTest extends TestCase
{
    public function testRetries(): void
    {
        self::assertTrue((new Job())->retry(fn(int $left) => $left < 2 ? true : throw new \RuntimeException(), 3));
        self::assertSame('some', pick(2));
    }

    public function testGivesUp(): void
    {
        self::assertFalse((new Job())->retry(fn() => throw new \RuntimeException(code: 3), 1));
    }
}
