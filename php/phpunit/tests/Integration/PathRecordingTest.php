<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Tests\Integration;

use OpCov\PHPUnit\Abort;
use OpCov\PHPUnit\Json;
use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;

final class PathRecordingTest extends TestCase
{
    /**
     * @return iterable<string, array{string, list<string>, string, bool}>
     */
    public static function runs(): iterable
    {
        yield 'phpunit12' => ['phpunit12', ['vendor/bin/phpunit'], 'opcov.json', true];
        yield 'phpunit13' => ['phpunit13', ['vendor/bin/phpunit'], 'opcov.json', true];
        yield 'pest4' => ['pest4', ['vendor/bin/pest'], 'opcov.json', true];
        yield 'pest5' => ['pest5', ['vendor/bin/pest'], 'opcov.json', true];
        yield 'without the parameter' => [
            'phpunit12',
            ['vendor/bin/paratest', '-c', 'paratest.xml', '-p', '1'],
            'opcov.1.json',
            false,
        ];
    }

    /**
     * @param list<string> $runner
     */
    #[DataProvider('runs')]
    public function testTheParameterDecidesWhetherPathsAreRecorded(
        string $name,
        array $runner,
        string $report,
        bool $recorded,
    ): void {
        $fixture = Fixture::runner($name);
        $fixture->clean();
        $process = $fixture->launch($runner);

        self::assertNotSame(Abort::EXIT_CODE, $process->exitCode, $process->describe());

        $files = Json::object($fixture->report($report)->document['files'] ?? null, 'files');
        $functions = Json::object(
            Json::object($files['src/Label.php'] ?? null, 'file')['functions'] ?? null,
            'functions',
        );
        $function = Json::object($functions['Fixture\Label::format'] ?? null, 'function');

        self::assertSame($recorded, array_key_exists('paths', $function));
    }

    public function testARunThatShouldRecordPathsButDoesNotFails(): void
    {
        $fixture = Fixture::runner('phpunit12');
        $process = $fixture->php([
            '-d',
            $fixture->extensionSetting(),
            '-d',
            'opcov.enabled=1',
            '-d',
            'opcov.collect_paths=../src',
            'vendor/bin/phpunit',
        ]);

        self::assertSame(Abort::EXIT_CODE, $process->exitCode, $process->describe());
        self::assertStringContainsString(
            'the "path_coverage" parameter is "true" but opcov.path_coverage is off',
            $process->errors,
        );
    }
}
