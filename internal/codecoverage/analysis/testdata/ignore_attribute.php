<?php
namespace Tests;

use PHPUnit\Framework\Attributes\CodeCoverageIgnore;
use PHPUnit\Framework\Attributes as PA;

#[CodeCoverageIgnore]
final class Ignored
{
    public function a(): void
    {
        echo 1;
    }
}

final class PartlyIgnored
{
    #[CodeCoverageIgnore]
    public function ignored(): void
    {
        echo 1;
    }

    #[\PHPUnit\Framework\Attributes\CodeCoverageIgnore]
    public function alsoIgnored(): void
    {
        echo 2;
    }

    #[PA\CodeCoverageIgnore, \Other]
    #[Another(1, 2)]
    public function third(
        #[CodeCoverageIgnore] int $p,
        #[\SensitiveParameter] $q,
    ): void {
        echo 3;
    }

    #[
        CodeCoverageIgnore
    ]
    public int $prop = 1;

    #[CodeCoverageIgnore]
    const C = 1;

    public function closures()
    {
        $a = #[CodeCoverageIgnore] function () {
            return 1;
        };
        $b = #[CodeCoverageIgnore] static fn () => 2;
        $c = new #[CodeCoverageIgnore] class {
            public function x() {}
        };
    }
}

#[CodeCoverageIgnore]
function ignoredFunction()
{
    return 1;
}

#[CodeCoverageIgnore]
enum E { case A; }

#[CodeCoverageIgnore]
trait T {}

#[CodeCoverageIgnore]
interface I {}

#[Attr]
/** @codeCoverageIgnore */
function docAfterAttribute()
{
}

/** @codeCoverageIgnore */
#[Attr]
function docBeforeAttribute()
{
}
