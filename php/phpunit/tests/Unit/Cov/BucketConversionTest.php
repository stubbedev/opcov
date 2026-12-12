<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Tests\Unit\Cov;

use InvalidArgumentException;
use OpCov\PHPUnit\Cov\Command;
use OpCov\PHPUnit\Cov\Report;
use OpCov\PHPUnit\Tests\Unit\TemporaryDirectory;
use Override;
use PHPUnit\Framework\TestCase;
use SebastianBergmann\CodeCoverage\Data\ProcessedCodeCoverageData;
use SebastianBergmann\CodeCoverage\Serialization\Unserializer;

final class BucketConversionTest extends TestCase
{
    private const string SOURCE = <<<'PHP'
        <?php

        function seed(): int
        {
            return 1;
        }

        function warm(): int
        {
            return 2;
        }

        PHP;

    private TemporaryDirectory $directory;

    #[Override]
    protected function setUp(): void
    {
        $this->directory = TemporaryDirectory::create();
    }

    #[Override]
    protected function tearDown(): void
    {
        $this->directory->remove();
    }

    public function testABucketIsNoTestOfTheCodeCoverageData(): void
    {
        $source = $this->directory->write('src/seed.php', self::SOURCE);
        $report = $this->directory->write(
            'opcov.json',
            (string) json_encode([
                'schema' => 'opcov-report/2',
                'generator' => ['opcov' => '0.1.0', 'php' => PHP_VERSION, 'zts' => false, 'vm' => 'HYBRID'],
                'settings' => ['collect_paths' => ['src'], 'exclude_paths' => [], 'exclude_pattern' => null],
                'paths' => ['mode' => 'relative', 'root' => $this->directory->path],
                'tests' => [['bucket' => 'bootstrap'], 'T::a', ['bucket' => 'providers', 'class' => 'T']],
                'files' => [
                    'src/seed.php' => [
                        'sha256' => hash_file('sha256', $source),
                        'lines' => ['5' => [0, 1, 2], '10' => [0, 2]],
                        'functions' => [
                            'seed' => ['span' => null, 'outcomes' => [], 'loops' => []],
                            'warm' => ['span' => null, 'outcomes' => [], 'loops' => []],
                        ],
                    ],
                ],
            ]),
        );
        $cov = $this->directory->path . '/coverage.cov';

        self::assertSame(0, Command::run([$report, $cov], static function (string $message): void {
            self::fail($message);
        }));

        $serialized = new Unserializer()->unserialize($cov);
        $data = $serialized['codeCoverage'];
        self::assertInstanceOf(ProcessedCodeCoverageData::class, $data);
        $names = $data->testIds();
        $tested = [];

        foreach (array_values($data->lineCoverage())[0] ?? [] as $line => $tests) {
            $tested[$line] = array_map(
                static fn(int $index): string => $names[$index] ?? '?',
                array_keys($tests ?? []),
            );
        }

        self::assertSame(['T::a'], array_keys($serialized['testResults']));
        self::assertNotContains('bootstrap', $names);
        self::assertNotContains('data providers of T', $names);
        self::assertSame(['T::a'], $tested[5] ?? null);
        self::assertSame([], $tested[10] ?? null);
    }

    public function testAMalformedBucketIsRefused(): void
    {
        $this->expectException(InvalidArgumentException::class);
        $this->expectExceptionMessageIsOrContains(
            'tests[1] is not a bucket: bootstrap or between_tests without a class, or providers or class_setup with one',
        );

        Report::fromJson(
            '{"schema":"opcov-report/2","generator":{"opcov":"0.1.0"},"paths":{"mode":"absolute"},'
            . '"tests":["T::a",{"bucket":"bootstrap","class":"T"}],"files":{}}',
        );
    }
}
