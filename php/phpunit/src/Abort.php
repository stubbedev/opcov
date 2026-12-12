<?php

declare(strict_types=1);

namespace OpCov\PHPUnit;

use Closure;
use Throwable;

final class Abort
{
    public const int EXIT_CODE = 3;

    /**
     * @param Closure(): void $work
     */
    public static function unlessDone(string $attempt, Closure $work): void
    {
        try {
            $work();
        } catch (Throwable $cause) {
            self::because($attempt, $cause);
        }
    }

    public static function because(string $attempt, Throwable $cause): never
    {
        fwrite(STDERR, sprintf('opcov: %s failed: %s (%s)%s', $attempt, $cause->getMessage(), $cause::class, PHP_EOL));

        exit(self::EXIT_CODE);
    }
}
