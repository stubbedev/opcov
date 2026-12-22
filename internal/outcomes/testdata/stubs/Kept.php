<?php

namespace App\Overlaid;

use App\Models\File;
use Illuminate\Support\Collection;

final class Kept
{
    /** @param Collection<int, File> $files */
    public function readsPlain(Collection $files, Hooked $hooked): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $total = $hooked->plain;
        foreach ($files as $pastPlainRead) {
        }
    }

    /** @param Collection<int, File> $files */
    public function readsHook(Collection $files, Hooked $hooked): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $total = $hooked->read;
        foreach ($files as $pastGetHook) {
        }
    }

    /** @param Collection<int, File> $files */
    public function readsMagic(Collection $files, Hooked $hooked): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $total = $hooked->magic;
        foreach ($files as $pastMagicGet) {
        }
    }

    /** @param Collection<int, File> $files */
    public function counts(Collection $files, Hooked $hooked): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $hooked->written++;
        foreach ($files as $pastSetHook) {
        }
    }

    public function groups(): void
    {
        $files = File::query()->get();
        if ($files->isEmpty()) {
            return;
        }
        $chunks = $files->chunk(2);
        $copies = $chunks->values();
        foreach ($copies as $keptCopy) {
            foreach ($keptCopy as $inKeptCopy) {
            }
        }
        foreach ($chunks as $chunk) {
            $chunk->pop();
        }
        foreach ($copies as $copy) {
            foreach ($copy as $inCopyOfDrained) {
            }
        }
    }

    /** @param Collection<int, File> $files */
    public function leavesThroughFinally(Collection $files, int $times): void
    {
        while ($times > 0) {
            try {
                if ($files->isEmpty()) {
                    return;
                }
                break;
            } finally {
                $files->pop();
            }
        }
        foreach ($files as $pastFinally) {
        }
    }

    /** @param Collection<int, File> $files */
    public function breaksOut(Collection $files, int $times): void
    {
        for (;;) {
            try {
                if ($files->isEmpty()) {
                    return;
                }
                break;
            } finally {
                $files->pop();
            }
        }
        foreach ($files as $pastDrainingFinally) {
        }
    }

    /** @param Collection<int, File> $files */
    public function unguardedCase(Collection $files, int $kind): void
    {
        switch ($kind) {
            case 1:
                break;
            default:
                if ($files->isEmpty()) {
                    return;
                }
        }
        foreach ($files as $pastUnguardedCase) {
        }
    }

    /** @param Collection<int, File> $files */
    public function drainingCase(Collection $files, int $kind): void
    {
        if ($files->isEmpty()) {
            return;
        }
        switch ($kind) {
            case 1:
                $files->pop();
            case 2:
                foreach ($files as $pastDrainingCase) {
                }
        }
    }

    /**
     * @param Collection<int, File> $files
     * @param Collection<int, File> $other
     */
    public function chosen(Collection $files, Collection $other, bool $flag): void
    {
        if ($files->isEmpty()) {
            return;
        }
        foreach ($flag ? $files : $files->values() as $eitherGuarded) {
        }
        foreach ($flag ? $files : $other as $eitherUnguarded) {
        }
    }

    /** @param Collection<int, File> $other */
    public function skipped(Collection $other, ?Collection $maybe): void
    {
        $files = File::query()->get();
        if ($files->isEmpty()) {
            return;
        }
        $maybe?->first($other = $files->values());
        foreach ($other as $assignedPastNullsafe) {
        }
    }

    /** @param array<int, string> $names */
    public function generated(array $names, Hooked $hooked): int
    {
        $files = File::query()->get();
        if ($files->isEmpty()) {
            return 0;
        }
        $generated = $files->map(function (File $file) {
            yield $file;

            return null;
        });
        if ($generated->first() === null) {
            return 1;
        }
        $found = $hooked->get();
        if ($found->isEmpty()) {
            return 2;
        }
        if ($found->first() === null) {
            return 3;
        }
        $row = [$names[0]];
        if ($row === [null]) {
            return 4;
        }
        if ($row === []) {
            return 5;
        }
        return 6;
    }

    public function arguments(Collection $files): void
    {
        $files = File::query()->get();
        if ($files->isEmpty()) {
            return;
        }
        $arguments = func_get_args();
        $arguments[0]->pop();
        foreach ($files as $pastArguments) {
        }
    }

    /** @param array<int, string> $names */
    public function named(Collection $files, array $names): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $kept = array_filter($names, 'App\Overlaid\drain');
        foreach ($files as $pastNamedCallback) {
        }
    }
}

function drain(string $name): bool
{
    return $name !== '';
}
