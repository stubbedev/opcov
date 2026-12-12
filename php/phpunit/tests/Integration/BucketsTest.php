<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Tests\Integration;

use PHPUnit\Framework\TestCase;

final class BucketsTest extends TestCase
{
    private const string PROVIDERS = 'data providers of Fixture\Buckets\Tests\ProviderTest';

    private const string CLASS_SETUP = 'class setup of Fixture\Buckets\Tests\ProviderTest';

    private const string SCHEMA = 'src/Buckets/Schema.php';

    private const string REGISTRY = 'src/Buckets/Registry.php';

    public function testWhatRunsWhileProvidersClassSetupAndBootstrapRunIsRecordedInBuckets(): void
    {
        $report = $this->runBuckets([]);
        $hits = $report->hitsByLine();

        self::assertSame(
            [
                'Fixture\Buckets\Tests\ProviderTest::testTheProviderReadsTheSchema#range',
                'Fixture\Buckets\Tests\SchemaTest::testARangeHasTwoArguments',
                'bootstrap',
                self::PROVIDERS,
                self::CLASS_SETUP,
            ],
            $report->tests(),
        );

        $define = array_filter(
            $hits[self::SCHEMA] ?? [],
            static fn(int $line): bool => $line >= 25,
            ARRAY_FILTER_USE_KEY,
        );
        self::assertNotSame([], $define);

        foreach ($define as $line => $tests) {
            self::assertSame([self::PROVIDERS], $tests, sprintf('Schema.php line %d', $line));
        }

        self::assertSame(['bootstrap'], $hits[self::REGISTRY][15] ?? null);
        self::assertSame([self::CLASS_SETUP], $hits[self::REGISTRY][25] ?? null);
        self::assertSame([self::CLASS_SETUP], $hits[self::REGISTRY][30] ?? null);
    }

    public function testTheFullRunRecordsEverythingARunOfOneOfItsFilesRecords(): void
    {
        $single = Covered::in($this->runBuckets(['../buckets/SchemaTest.php']));
        $full = Covered::in($this->runBuckets([]));

        self::assertNotSame([], $single);
        self::assertSame([], array_values(array_diff($single, $full)));
    }

    /**
     * @param list<string> $arguments
     */
    private function runBuckets(array $arguments): Report
    {
        $fixture = Fixture::runner('phpunit12');
        $fixture->clean();
        $process = $fixture->launch(['vendor/bin/phpunit', '-c', 'buckets.xml', ...$arguments]);

        self::assertSame(0, $process->exitCode, $process->describe());

        return $fixture->report('buckets.json');
    }
}
