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

    public function testABucketIsAppendedUnderItsLabel(): void
    {
        $source = $this->directory->write('src/seed.php', self::SOURCE);
        $report = $this->directory->write(
            'opcov.json',
            (string) json_encode([
                'schema' => 'opcov-report/2',
                'generator' => ['opcov' => '0.1.0', 'php' => PHP_VERSION, 'zts' => false, 'vm' => 'HYBRID'],
                'settings' => ['collect_paths' => ['src'], 'exclude_paths' => [], 'exclude_pattern' => null],
                'paths' => ['mode' => 'relative', 'root' => $this->directory->path],
                'tests' => ['T::a', ['bucket' => 'providers', 'class' => 'T']],
                'files' => [
                    'src/seed.php' => [
                        'sha256' => hash_file('sha256', $source),
                        'lines' => ['5' => [1]],
                        'functions' => ['seed' => ['span' => null, 'outcomes' => [], 'loops' => []]],
                    ],
                ],
            ]),
        );
        $cov = $this->directory->path . '/coverage.cov';

        self::assertSame(0, Command::run([$report, $cov], static function (string $message): void {
            self::fail($message);
        }));

        $data = new Unserializer()->unserialize($cov)['codeCoverage'];
        self::assertInstanceOf(ProcessedCodeCoverageData::class, $data);
        $names = $data->testIds();
        $lines = array_values($data->lineCoverage())[0] ?? [];

        self::assertSame(
            ['data providers of T'],
            array_map(static fn(int $index): string => $names[$index] ?? '?', array_keys($lines[5] ?? [])),
        );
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
