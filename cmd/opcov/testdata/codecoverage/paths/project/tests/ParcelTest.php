<?php

namespace Tests;

use App\Parcel;
use PHPUnit\Framework\Attributes\CoversClass;
use PHPUnit\Framework\Attributes\CoversMethod;
use PHPUnit\Framework\TestCase;

#[CoversClass(Parcel::class)]
final class ParcelTest extends TestCase
{
    public function testPrice(): void
    {
        self::assertSame(23, (new Parcel(12))->price(false, [1, 0, 2]));
        self::assertSame(20, (new Parcel(1))->price(true, []));
    }

    public function testLabel(): void
    {
        self::assertSame('-', (new Parcel(1))->label(null));
        self::assertSame('Aarhus', (new Parcel(1))->label('Aarhus'));
    }
}
