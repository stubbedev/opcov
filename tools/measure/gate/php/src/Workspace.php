<?php

declare(strict_types=1);

namespace Opcov\Measure\Gate;

use Opcov\Measure\Toolchain;

final readonly class Workspace
{
    private function __construct(
        public string $project,
        public string $results,
        private string $runner,
    ) {
    }

    public static function open(Branch $branch, Toolchain $toolchain): self
    {
        return new self($branch->project->fetch($toolchain), $branch->directory($toolchain), $branch->project->runner);
    }

    public function runner(): string
    {
        return "$this->project/$this->runner";
    }

    public function opcovReport(): string
    {
        return "$this->results/opcov.json";
    }

    public function xdebugCoverage(): string
    {
        return "$this->results/xdebug.cov";
    }

    public function opcovGate(): string
    {
        return "$this->results/gate-opcov.json";
    }

    public function referenceGate(): string
    {
        return "$this->results/gate-xdebug.json";
    }

    public function timings(): string
    {
        return "$this->results/timings.json";
    }

    public function log(string $name): string
    {
        return "$this->results/logs/$name.log";
    }
}
