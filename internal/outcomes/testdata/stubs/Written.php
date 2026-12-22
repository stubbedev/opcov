<?php

namespace App\Overlaid;

use App\Models\File;
use Illuminate\Support\Collection;

final class Written
{
    /** @param list<array{kind: int, name: string}> $rows */
    public function grouped(array $rows): void
    {
        $groups = [];
        foreach ($rows as $row) {
            $groups[$row['kind']][] = $row['name'];
        }
        foreach ($groups as $writtenGroup) {
            foreach ($writtenGroup as $inWrittenGroup) {
            }
        }
    }

    /** @param list<array{kind: int, name: string}> $rows */
    public function popped(array $rows, int $kind): void
    {
        $groups = [];
        foreach ($rows as $row) {
            $groups[$row['kind']][] = $row['name'];
        }
        array_pop($groups[$kind]);
        foreach ($groups as $poppedGroup) {
            foreach ($poppedGroup as $inPoppedGroup) {
            }
        }
    }

    /** @param list<array{kind: int, name: string}> $rows */
    public function unsetEntry(array $rows, int $kind): void
    {
        $groups = [];
        foreach ($rows as $row) {
            $groups[$row['kind']][] = $row['name'];
        }
        unset($groups[$kind][0]);
        foreach ($groups as $unsetGroup) {
            foreach ($unsetGroup as $inUnsetGroup) {
            }
        }
    }

    /** @param list<array{kind: int, name: string}> $rows */
    public function emptied(array $rows, int $kind): void
    {
        $groups = [];
        foreach ($rows as $row) {
            $groups[$row['kind']][] = $row['name'];
        }
        $groups[$kind] = [];
        foreach ($groups as $emptiedGroup) {
            foreach ($emptiedGroup as $inEmptiedGroup) {
            }
        }
    }

    /** @param list<array{kind: int, name: string}> $rows */
    public function referenced(array $rows): void
    {
        $groups = [];
        foreach ($rows as $row) {
            $groups[$row['kind']][] = $row['name'];
        }
        foreach ($groups as &$emptyLater) {
            $emptyLater = [];
        }
        foreach ($groups as $referencedGroup) {
            foreach ($referencedGroup as $inReferencedGroup) {
            }
        }
    }

    /**
     * @param list<array{kind: int, name: string}> $rows
     * @param array<int, non-empty-list<string>> $names
     */
    public function looked(array $rows, array $names): void
    {
        $groups = [];
        foreach ($rows as $row) {
            $groups[$row['kind']] = $names[$row['kind']];
        }
        foreach ($groups as $lookedGroup) {
            foreach ($lookedGroup as $inLookedGroup) {
            }
        }
    }

    public function filled(): array
    {
        return ['a'];
    }

    public function assignedReturns(bool $flag): void
    {
        $filled = $this->filled();
        if ($flag) {
            array_pop($filled);
        }
        foreach ($filled as $poppedReturn) {
        }
        $either = $flag ? $this->filled() : [];
        foreach ($either as $eitherReturn) {
        }
        $again = $this->filled();
        $again = $this->filled();
        foreach ($again as $assignedTwice) {
        }
        $aliased = $this->filled();
        $reference = &$aliased;
        $reference = [];
        foreach ($aliased as $aliasedReturn) {
        }
    }

    public function pushed(): void
    {
        $files = File::query()->get();
        $files->push(null);
        if ($files->isEmpty()) {
            return;
        }
        if ($files->last() === null) {
            return;
        }
        $mapped = $files->map(fn (?File $file) => $file?->id);
        if ($mapped->first() === null) {
            return;
        }
    }

    /** @param array<int, string> $names */
    public function looksUp(array $names): void
    {
        $files = File::query()->get();
        if ($files->isEmpty()) {
            return;
        }
        $found = $files->map(fn (File $file) => $names[$file->id]);
        if ($found->first() === null) {
            return;
        }
        if ($files->first(null, null) === null) {
            return;
        }
        if ($files->count() === 0) {
            return;
        }
        if ($files->isNotEmpty()) {
            return;
        }
    }

    public function documentedRows(): void
    {
        File::query()->chunk(100, /** @param Collection<int, Written> $rows */ function (Collection $rows): void {
            if ($rows->first() instanceof File) {
                return;
            }
        });
    }
}
