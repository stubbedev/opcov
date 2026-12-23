<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Branch;

use InvalidArgumentException;
use SebastianBergmann\CodeCoverage\Driver\Driver;

/**
 * @phpstan-import-type BranchType from Branch
 * @phpstan-type FunctionCoverageType array{branches: array<int, BranchType>, paths: array<int, never>}
 */
final readonly class FunctionBranches
{
    /**
     * @param non-empty-string $name
     * @param array<int<0, max>, Branch> $branches
     * @param array<string, int<0, max>> $outcomes outcome numbers by id
     * @param array<string, array<string, int<0, max>>> $loops branch numbers by loop id and finding
     * @param array<int<0, max>, BranchType> $unexecuted
     */
    private function __construct(
        public string $name,
        public array $branches,
        private array $outcomes,
        private array $loops,
        private array $unexecuted,
    ) {}

    /**
     * @param non-empty-string $name
     * @param list<Outcome> $outcomes
     * @param list<Loop> $loops
     */
    public static function of(string $name, array $outcomes, array $loops): self
    {
        $branches = [];
        $outcomeNumbers = [];
        $loopNumbers = [];

        foreach ($outcomes as $outcome) {
            $outcomeNumbers[Id::Outcome->of($outcome->number)] = $outcome->number;

            if ($outcome->kind->countsTowardVerdict()) {
                $branches[$outcome->number] = $outcome->branch;
            }
        }

        $firstLoopBranch = $outcomeNumbers === [] ? 0 : max($outcomeNumbers) + 1;

        foreach ($loops as $loop) {
            $loopNumbers[Id::Loop->of($loop->number)] = $loop->numbers($firstLoopBranch);
            $branches = array_replace($branches, $loop->branches($firstLoopBranch));
        }

        return new self(
            $name,
            $branches,
            $outcomeNumbers,
            $loopNumbers,
            array_map(
                /** @return BranchType */
                static fn(Branch $branch): array => $branch->coverage(Driver::BRANCH_NOT_HIT),
                $branches,
            ),
        );
    }

    /**
     * @param array<string, true> $outcomes taken outcome ids
     * @param array<string, array<string, true>> $loops findings by loop id, as \opcov\stop() reports them
     *
     * @return array<int<0, max>, true> taken branch and outcome numbers
     */
    public function taken(array $outcomes, array $loops): array
    {
        $taken = [];

        foreach ($outcomes as $id => $_) {
            $number = $this->outcomes[$id] ?? throw new InvalidArgumentException(sprintf(
                '%s has no outcome %s',
                $this->name,
                $id,
            ));
            $taken[$number] = true;
        }

        foreach ($loops as $id => $findings) {
            foreach ($findings as $name => $_) {
                $number = $this->loops[$id][$name] ?? throw $this->unknownFinding($id, $name);
                $taken[$number] = true;
            }
        }

        return $taken;
    }

    /**
     * @param array<int<0, max>, true> $taken
     *
     * @return FunctionCoverageType
     */
    public function coverage(array $taken): array
    {
        $branches = $this->unexecuted;

        foreach (array_intersect_key($taken, $branches) as $number => $_) {
            $branches[$number]['hit'] = Driver::BRANCH_HIT;
        }

        return ['branches' => $branches, 'paths' => []];
    }

    private function unknownFinding(string $loop, string $finding): InvalidArgumentException
    {
        $what = sprintf('%s loop %s', $this->name, $loop);
        $known = LoopFinding::parse($finding, $what);

        return new InvalidArgumentException(sprintf('%s has no finding "%s"', $what, $known->value));
    }
}
