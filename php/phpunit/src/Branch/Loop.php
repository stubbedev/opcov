<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Branch;

use OpCov\PHPUnit\Json;

final readonly class Loop
{
    /**
     * @param int<0, max> $number
     * @param array<value-of<LoopFinding>, Branch> $findings
     */
    private function __construct(
        public int $number,
        private array $findings,
    ) {}

    /**
     * @param array<array-key, mixed> $loop
     */
    public static function fromArray(array $loop, string $what, int $testCount): self
    {
        $number = Id::Loop->number(Json::string($loop['id'] ?? null, $what . '.id'), $what . '.id');
        $site = Json::nonNegativeInt($loop['site'] ?? null, $what . '.site');
        $line = Json::positiveInt($loop['line'] ?? null, $what . '.line');
        $second = new Branch($site, $line, Json::hits($loop['second'] ?? null, $what . '.second', $testCount));

        if (($loop['zero'] ?? null) === null) {
            return new self($number, [LoopFinding::Second->value => $second]);
        }

        return new self($number, [
            LoopFinding::Zero->value => new Branch(
                $site,
                $line,
                Json::hits($loop['zero'], $what . '.zero', $testCount),
            ),
            LoopFinding::Second->value => $second,
        ]);
    }

    /**
     * @param int<0, max> $first the branch number of the zero finding of loop l0
     *
     * @return array<value-of<LoopFinding>, int<0, max>> branch numbers by finding
     */
    public function numbers(int $first): array
    {
        $numbers = [];

        foreach (array_keys($this->findings) as $finding) {
            $numbers[$finding] = LoopFinding::from($finding)->branch($first, $this->number);
        }

        return $numbers;
    }

    /**
     * @param int<0, max> $first the branch number of the zero finding of loop l0
     *
     * @return array<int<0, max>, Branch>
     */
    public function branches(int $first): array
    {
        return array_combine($this->numbers($first), $this->findings);
    }
}
