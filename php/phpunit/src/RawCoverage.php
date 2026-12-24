<?php

declare(strict_types=1);

namespace OpCov\PHPUnit;

use OpCov\PHPUnit\Branch\FunctionBranches;
use SebastianBergmann\CodeCoverage\Data\RawCodeCoverageData;
use SebastianBergmann\CodeCoverage\Driver\Driver as CodeCoverageDriver;

/**
 * @phpstan-import-type FunctionCoverageType from FunctionBranches
 */
final class RawCoverage
{
    /**
     * @var array<non-empty-string, array<positive-int, int>>
     */
    private array $lines = [];

    /**
     * @var array<non-empty-string, array<non-empty-string, FunctionCoverageType>>
     */
    private array $functions = [];

    /**
     * @param non-empty-string $file
     * @param list<positive-int> $lines
     */
    public function unexecutedLines(string $file, array $lines): void
    {
        $this->addLines($file, $lines, CodeCoverageDriver::LINE_NOT_EXECUTED);
    }

    /**
     * @param non-empty-string $file
     * @param list<positive-int> $lines
     */
    public function executedLines(string $file, array $lines): void
    {
        $this->addLines($file, $lines, CodeCoverageDriver::LINE_EXECUTED);
    }

    /**
     * @param non-empty-string $file
     * @param array<non-empty-string, FunctionCoverageType> $functions
     */
    public function functions(string $file, array $functions): void
    {
        if ($functions === []) {
            return;
        }

        $this->functions[$file] = array_replace($this->functions[$file] ?? [], $functions);
    }

    /**
     * @param non-empty-string $file
     * @param list<positive-int> $lines
     */
    private function addLines(string $file, array $lines, int $status): void
    {
        if ($lines === []) {
            return;
        }

        $this->lines[$file] = array_replace($this->lines[$file] ?? [], array_fill_keys($lines, $status));
    }

    public function build(): RawCodeCoverageData
    {
        if (method_exists(RawCodeCoverageData::class, 'fromLineAndBranchCoverage')) {
            return RawCodeCoverageData::fromLineAndBranchCoverage($this->lines, $this->functions);
        }

        $files = [];

        foreach (array_keys($this->lines + $this->functions) as $file) {
            $files[$file] = ['lines' => $this->lines[$file] ?? [], 'functions' => $this->functions[$file] ?? []];
        }

        return RawCodeCoverageData::fromXdebugWithPathCoverage($files);
    }
}
