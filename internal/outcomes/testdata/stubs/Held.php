<?php

namespace App\Overlaid;

use App\Models\File;
use App\Models\Tagged;
use Illuminate\Support\Collection;
use Illuminate\Support\LazyCollection;

final class Held
{
    /** @var Collection<int, File> */
    private Collection $kept;

    private int $count = 0;

    /** @param Collection<int, File> $files */
    public function aliased(Collection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $alias = $files;
        foreach ($files as $beforeAliasPop) {
        }
        $alias->pop();
        foreach ($files as $afterAliasPop) {
        }
    }

    /** @param Collection<int, File> $files */
    public function written(Collection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $files[0] = new File();
        foreach ($files as $afterOffset) {
        }
    }

    public function property(): void
    {
        if ($this->kept->isEmpty()) {
            return;
        }
        foreach ($this->kept as $ofProperty) {
        }
    }

    /**
     * @param Collection<int, File> $files
     * @param Collection<int, File> $other
     */
    public function branches(Collection $files, Collection $other, bool $flag): void
    {
        if ($flag || $files->isEmpty()) {
            foreach ($files as $eitherGuard) {
            }
            return;
        }
        foreach ($files as $neitherGuard) {
        }
        if ($flag && $other->isNotEmpty()) {
            foreach ($other as $bothGuards) {
            }
        }
        foreach ($other as $pastBothGuards) {
        }
        if ($other->isEmpty()) {
            $this->count = 1;
        }
        foreach ($other as $pastFallingGuard) {
        }
    }

    /** @param Collection<int, File> $files */
    public function looped(Collection $files, int $times): void
    {
        if ($files->isEmpty()) {
            return;
        }
        for ($i = 0; $i < $times; $i++) {
            foreach ($files as $drainedInLoop) {
            }
            $files->pop();
        }
    }

    /** @param Collection<int, File> $files */
    public function reassigned(Collection $files, int $times): void
    {
        if ($files->isEmpty()) {
            return;
        }
        while ($times > 0) {
            foreach ($files as $reassignedInLoop) {
            }
            $times--;
            if ($times === 3) {
                continue;
            }
            $files = File::query()->get();
        }
    }

    /** @param Collection<int, File> $files */
    public function quietLoop(Collection $files, int $times): void
    {
        if ($files->isEmpty()) {
            return;
        }
        for ($i = 0; $i < $times; $i++) {
            foreach ($files as $inQuietLoop) {
            }
        }
    }

    /** @param Collection<int, File> $files */
    public function guardedInLoop(Collection $files, int $times): void
    {
        for ($i = 0; $i < $times; $i++) {
            if ($files->isNotEmpty()) {
                break;
            }
        }
        foreach ($files as $pastBreak) {
        }
    }

    /** @param Collection<int, File> $files */
    public function tried(Collection $files): void
    {
        try {
            if ($files->isEmpty()) {
                return;
            }
            $this->touch();
        } catch (\RuntimeException $failure) {
            foreach ($files as $caught) {
            }
        } finally {
            foreach ($files as $finally) {
            }
        }
    }

    /** @param Collection<int, File> $files */
    public function caughtBeforeTheGuard(Collection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
        try {
            $this->count = 2;
        } catch (\RuntimeException $failure) {
            foreach ($files as $caughtPastWrite) {
            }
        }
    }

    /** @param Collection<int, File> $files */
    public function switched(Collection $files, int $kind): void
    {
        switch ($kind) {
            case 1:
                if ($files->isEmpty()) {
                    break;
                }
                foreach ($files as $inCase) {
                }
            case 2:
                foreach ($files as $fallenInto) {
                }
                break;
        }
        foreach ($files as $pastSwitch) {
        }
    }

    /** @param Collection<int, File> $files */
    public function callback(Collection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
        foreach ($files->map(fn (File $file): int => 1) as $quietMap) {
        }
        foreach ($files->map(fn (File $file) => $files->pop()) as $drainingMap) {
        }
        foreach ($files as $pastDrainingMap) {
        }
    }

    public function freshCallback(): void
    {
        $files = File::query()->get();
        if ($files->isEmpty()) {
            return;
        }
        $ids = $files->map(fn (File $file) => $file->save());
        foreach ($files as $pastForeignCallback) {
        }
        foreach ($ids as $ofForeignCallback) {
        }
        $files->map(fn (File $file) => $files->pop());
        foreach ($files as $pastOwnCallback) {
        }
    }

    public function captured(): void
    {
        $files = File::query()->get();
        if ($files->isEmpty()) {
            return;
        }
        $drain = function () use ($files): void {
            $files->pop();
        };
        foreach ($files as $beforeCapturedCall) {
        }
        $drain();
        foreach ($files as $pastCapturedCall) {
        }
    }

    public function byReference(): void
    {
        $files = File::query()->get();
        if ($files->isEmpty()) {
            return;
        }
        $clear = function () use (&$files): void {
            $files = new Collection([]);
        };
        foreach ($files as $capturedByReference) {
        }
    }

    public function stored(): void
    {
        $files = File::query()->get();
        if ($files->isEmpty()) {
            return;
        }
        $this->kept = $files;
        $this->touch();
        foreach ($files as $pastStoring) {
        }
    }

    public function chunked(int $size): void
    {
        $files = File::query()->get();
        $chunks = $files->chunk(10);
        foreach ($chunks as $unguardedChunks) {
            foreach ($unguardedChunks as $inUnguardedChunk) {
            }
            $unguardedChunks->pop();
            foreach ($unguardedChunks as $inDrainedChunk) {
            }
        }
        foreach ($chunks as $again) {
            foreach ($again as $inChunkDrainedBefore) {
            }
        }
        if ($files->isEmpty()) {
            return;
        }
        foreach ($files->chunk($size) as $unknownSize) {
        }
        foreach ($files->chunk(0) as $zeroSize) {
        }
    }

    /** @param LazyCollection<int, File> $files */
    public function lazy(LazyCollection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
        foreach ($files as $replayed) {
        }
    }

    /** @param Collection<int, Tagged> $tagged */
    public function keyed(Collection $tagged): void
    {
        if ($tagged->isEmpty()) {
            return;
        }
        $tagged->toArray();
        foreach ($tagged as $pastQuietItems) {
        }
    }

    /** @param Collection<int, Noisy> $noisy */
    public function keyedNoisily(Collection $noisy): void
    {
        if ($noisy->isEmpty()) {
            return;
        }
        $noisy->toArray();
        foreach ($noisy as $pastNoisyItems) {
        }
    }

    /** @param Collection<int, File> $files */
    public function arguments(Collection $files): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $files->first($this->touch(...));
        foreach ($files as $pastForeignArgument) {
        }
    }

    /**
     * @param Collection<int, File> $files
     * @param array<int, int> $ids
     */
    public function functions(Collection $files, array $ids): void
    {
        if ($files->isEmpty()) {
            return;
        }
        $total = count($ids) + strlen('files');
        foreach ($files as $pastPureCalls) {
        }
        array_map($this->touch(...), $ids);
        foreach ($files as $pastCallable) {
        }
    }

    /** @param Collection<int, File> $files */
    public function jumped(Collection $files, bool $flag): void
    {
        if ($flag) {
            goto loop;
        }
        if ($files->isEmpty()) {
            return;
        }
        loop:
        foreach ($files as $pastLabel) {
        }
    }

    /** @param Collection<int, File> $files */
    public function counted(Collection $files, ?Collection $maybe): void
    {
        if ($maybe?->isEmpty()) {
            return;
        }
        foreach ($maybe as $nullsafeGuard) {
        }
        if ($files->isEmpty()) {
            return;
        }
        foreach ($files->values() as $copied) {
        }
        $all = $files->all();
        array_pop($all);
        foreach ($all as $poppedCopy) {
        }
        foreach ($files->values()->filter() as $filteredCopy) {
        }
    }

    private function touch(mixed ...$given): void
    {
    }
}
