<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Tests\Unit\Cov;

use OpCov\PHPUnit\Cov\Converter;
use OpCov\PHPUnit\Cov\Report;
use PHPUnit\Framework\TestCase;
use ReflectionProperty;
use SebastianBergmann\Comparator\Comparator;

final class StrictCoverageConversionTest extends TestCase
{
    private const string REPORT = <<<'JSON'
        {"schema":"opcov-report/2","generator":{"opcov":"0.1.0"},"paths":{"mode":"absolute"},"tests":[],"files":{}}
        JSON;

    public function testComparatorsAreExemptFromStrictCoverageAsPHPUnitExemptsThem(): void
    {
        $coverage = Converter::convert(Report::fromJson(self::REPORT));
        $exempt = new ReflectionProperty($coverage, 'parentClassesExcludedFromUnintentionallyCoveredCodeCheck');

        self::assertSame([Comparator::class], $exempt->getValue($coverage));
    }
}
