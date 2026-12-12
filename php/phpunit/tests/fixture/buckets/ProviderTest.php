<?php

declare(strict_types=1);

namespace Fixture\Buckets\Tests;

use Fixture\Buckets\Kind;
use Fixture\Buckets\Registry;
use Fixture\Buckets\Schema;
use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;

final class ProviderTest extends TestCase
{
    public static function setUpBeforeClass(): void
    {
        Registry::openClass();
    }

    public static function tearDownAfterClass(): void
    {
        Registry::closeClass();
    }

    /**
     * @return iterable<string, array{int}>
     */
    public static function arities(): iterable
    {
        yield 'range' => [count(Schema::argsOf(Kind::Range))];
    }

    #[DataProvider('arities')]
    public function testTheProviderReadsTheSchema(int $arity): void
    {
        self::assertSame(2, $arity);
        self::assertSame('bootstrap', Registry::bootedBy());
    }
}
