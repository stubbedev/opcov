<?php

namespace App\Loops;

final class Builder extends Sheets
{
    use Counted;
    use RecordFields;

    private const int MAX_SWEEPS = 3;
    private const START = 5;
    private const string CODE_ALPHABET = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789';
    private const int CODE_HALF_LENGTH = 4;
    private const int NONE = 0;
    private const int ONE = 1;

    /**
     * @param non-empty-list<int>|non-empty-array<string, int> $union
     * @param non-empty-string $text
     * @param ?non-empty-list<int> $nullable
     */
    public function build(array $union, array $others, string $text, ?array $nullable): void
    {
        foreach ($this->rows() as $inherited) {
        }
        foreach ($this->counts() as $traited) {
        }
        $later = function (): void {
            foreach ($this->rows() as $closed) {
            }
        };
        foreach ($union as $unioned) {
        }
        foreach ($this->maybe() as $maybe) {
        }
        foreach ($others as $undocumented) {
        }
        foreach ($text as $character) {
        }
        foreach ($nullable as $nulled) {
        }
        foreach (self::listed() as $listed) {
        }
        foreach (helper() as $helped) {
        }
        foreach ($this->shaped() as $shape) {
        }
        foreach ($this->optional() as $optionalShape) {
        }
        /** @var non-empty-array<string, int> $annotated */
        $annotated = $this->load();
        foreach ($annotated as $annotation) {
        }
        /** @var non-empty-list<int> $annotatedList */
        $annotatedList = $this->load();
        foreach ($annotatedList as $annotationList) {
        }
        foreach (array_slice([1, 2], 0, -1) as $sliced) {
        }
        foreach (array_slice(self::listed(), 0, -1) as $slicedList) {
        }
        foreach (array_slice([1, 2], self::NONE, -self::ONE) as $slicedConstant) {
        }
    }

    /** @param non-empty-list<int> $items */
    public function rewritten(array $items): void
    {
        $items = [];
        foreach ($items as $rewritten) {
        }
    }

    /** @param non-empty-list<int> $items */
    public function aliased(array $items): void
    {
        $alias = &$items;
        $alias = [];
        foreach ($items as $aliasedItem) {
        }
    }

    /** @param non-empty-list<int> $items */
    public function through(array $items): void
    {
        $alias = &$items;
        $items = [];
        foreach ($alias as $throughAlias) {
        }
    }

    public function chunkedGuarded(array $copiedFileIds): void
    {
        if (empty($copiedFileIds)) {
            return;
        }
        $chunkedGuardedChunks = array_chunk($copiedFileIds, 3);
        foreach ($chunkedGuardedChunks as $chunkedGuarded) {
        }
    }

    public function chunkedGuardedConstant(array $copiedFileIds): void
    {
        if (empty($copiedFileIds)) {
            return;
        }
        foreach (array_chunk($copiedFileIds, self::MAX_SWEEPS) as $chunkedGuardedConstant) {
        }
    }

    public function chunkedAssignedConstant(array $copiedFileIds): void
    {
        if (empty($copiedFileIds)) {
            return;
        }
        $chunkedConstantChunks = array_chunk($copiedFileIds, self::MAX_SWEEPS);
        foreach ($chunkedConstantChunks as $chunkedAssignedConstant) {
        }
    }

    public function chunkedUnguarded(array $copiedFileIds): void
    {
        $chunkedUnguardedChunks = array_chunk($copiedFileIds, 3);
        foreach ($chunkedUnguardedChunks as $chunkedUnguarded) {
        }
    }

    public function chunkedByZero(array $copiedFileIds): void
    {
        if (empty($copiedFileIds)) {
            return;
        }
        $chunkedByZeroChunks = array_chunk($copiedFileIds, 0);
        foreach ($chunkedByZeroChunks as $chunkedByZero) {
        }
    }

    /** @param non-empty-list<int> $copiedFileIds */
    public function chunked(array $copiedFileIds): void
    {
        foreach (array_chunk($copiedFileIds, 3) as $chunked) {
        }
        foreach (array_chunk($copiedFileIds, 3, true) as $chunkedKeys) {
        }
        foreach (array_chunk($copiedFileIds, 0) as $chunkedZero) {
        }
        foreach (array_chunk($copiedFileIds, self::MAX_SWEEPS) as $chunkedConstant) {
        }
        foreach (array_chunk($copiedFileIds, Builder::MAX_SWEEPS) as $chunkedNamedConstant) {
        }
        foreach (array_chunk($copiedFileIds, self::NONE) as $chunkedZeroConstant) {
        }
    }

    public function chunkedMaybeEmpty(array $maybeEmpty): void
    {
        foreach (array_chunk($maybeEmpty, 3) as $chunkedMaybeEmpty) {
        }
    }

    /** @param non-empty-list<int> $items */
    public function shared(array $items): void
    {
        $holder = ['items' => &$items];
        $holder['items'] = [];
        foreach ($items as $sharedItem) {
        }
    }

    /** @param non-empty-list<int> $items */
    public function captured(array $items): void
    {
        (function () use (&$items): void {
            $items = [];
        })();
        foreach ($items as $capturedItem) {
        }
    }

    public function sweep(int $limit): void
    {
        for ($sweep = 1; $sweep <= self::MAX_SWEEPS; $sweep++) {
        }
        for ($down = self::MAX_SWEEPS; (0 < $down); $down--) {
        }
        for ($paired = 0, $other = 10; $paired !== self::MAX_SWEEPS; $paired++) {
        }
        for ($late = self::START; $late < self::MAX_SWEEPS; $late++) {
        }
        for ($bounded = 0; $bounded < $limit; $bounded++) {
        }
        for ($counted = 0, $limit = 3; $counted < $limit; $counted++) {
        }
        for ($reassigned = 0, $reassigned = 7; $reassigned < 3; $reassigned++) {
        }
        for ($stepped = 0, $stepped++; $stepped < 3; $stepped++) {
        }
        for ($compound = 0; $compound < 3, $compound < self::MAX_SWEEPS; $compound++) {
        }
        for ($open = 0; ; $open++) {
            break;
        }
        $half = '';
        for ($code = 0; $code < self::CODE_HALF_LENGTH; $code++) {
            $half .= self::CODE_ALPHABET[random_int(0, strlen(self::CODE_ALPHABET) - 1)];
        }
    }

    /** @param non-empty-list<int> $ids */
    public function reloop(array $ids, bool $again): void
    {
        while ($again) {
            foreach ($ids as $reloopedId) {
            }
            $ids = [];
        }
    }

    public function rebound(bool $again): void
    {
        $bound = 3;
        while ($again) {
            for ($reboundStep = 0; $reboundStep < $bound; $reboundStep++) {
            }
            $bound = 0;
        }
    }

    /** @param array<string, int> $map */
    public function mapped(array $map, array $keys): void
    {
        if ($keys === []) {
            return;
        }
        foreach (array_map(fn ($key) => $map[$key], $keys) as $mappedValue) {
        }
        $mappedValues = array_map(fn ($key) => $map[$key], $keys);
        foreach ($mappedValues as $assignedMappedValue) {
        }
        foreach ([$map['a'], $map['b']] as $literalOfLookups) {
        }
    }

    /** @phpstan-return non-empty-list<int> */
    public static function listed(): array
    {
        return [1];
    }

    private function load(): array
    {
        return ['a' => 1];
    }

    /** @return array{id: int, name?: string} */
    private function shaped(): array
    {
        return ['id' => 1];
    }

    /** @return array{id?: int} */
    private function optional(): array
    {
        return [];
    }

    public function choices(Sheets $sheets): void
    {
        foreach (Choice::manualChoices() as $choice) {
        }
        foreach ($this->recordFieldParams() as $field) {
        }
        foreach ($this->someChoices(true) as $someChoice) {
        }
        foreach ($sheets->sheetNames() as $sheetName) {
        }
    }

    public function mappings(Settings $settings): void
    {
        $mappings = $settings->mappings();
        if ($mappings === null) {
            throw new \RuntimeException('no mappings');
        }
        foreach ($mappings as $guardedMapping) {
        }
        $unguarded = $settings->mappings();
        foreach ($unguarded as $unguardedMapping) {
        }
        $emptied = $settings->mappings();
        if ($emptied === null) {
            $emptied = [];
        }
        foreach ($emptied as $emptiedMapping) {
        }
        $listed = $settings->list();
        if ($listed === null) {
            throw new \RuntimeException('no list');
        }
        foreach ($listed as $listedMapping) {
        }
        foreach ($this->recordFieldNames() as $undocumentedField) {
        }
    }

    private function someChoices(bool $all): array
    {
        if ($all) {
            return Choice::manualChoices();
        }
        return [];
    }
}

final class FedFields
{
    private const array FIELDS = ['name', 'email', 'phone'];
    private const array KINDS = ['name' => 'string', 'email' => 'string', 'phone' => 'string'];

    /**
     * @param array<string, non-falsy-string> $labels
     * @param array<string, 1> $sizes
     */
    public function build(array $labels, array $sizes, array $unknown, string $name): void
    {
        foreach (array_slice($this->fields(), 0, -1) as $keptField) {
        }
        foreach (array_slice($this->fields(), 0, -3) as $slicedAway) {
        }
        foreach (array_slice($this->either($name), 0, -1) as $keptOfEither) {
        }
        foreach (array_filter([$labels['name']]) as $filteredLookup) {
        }
        foreach (array_filter($this->looked($labels)) as $filteredReturn) {
        }
        foreach (array_filter($this->fields()) as $filteredField) {
        }
        foreach (array_slice($this->fields(), $sizes['name']) as $slicedByLookup) {
        }
        foreach (array_pad($this->none(), 3, 'name') as $padded) {
        }
        $attributes = ['name' => $labels['name'], 'email' => $name];
        foreach (array_diff($this->kinds(), array_keys($attributes)) as $remainingKind) {
        }
        foreach (array_diff($this->kinds(), $unknown) as $kindBesidesUnknown) {
        }
        foreach (array_diff($this->kinds(), array_keys($unknown)) as $kindBesidesKeys) {
        }
        foreach (array_diff($this->repeated(), ['name']) as $repeatedField) {
        }
        foreach (array_diff($this->fields(), ['name', 'email', 'phone', 'city']) as $removedField) {
        }
        foreach (array_diff([$labels['name'], 'email'], ['email']) as $lookedUpField) {
        }
        foreach (array_diff($this->labelled($labels), ['email', 'phone']) as $labelledField) {
        }
    }

    private function fields(): array
    {
        return self::FIELDS;
    }

    private function kinds(): array
    {
        return array_keys(self::KINDS);
    }

    private function repeated(): array
    {
        return ['name', 'name', 'name'];
    }

    private function none(): array
    {
        return [];
    }

    /** @param array<string, non-falsy-string> $labels */
    private function looked(array $labels): array
    {
        return [$labels['name']];
    }

    private function labelled(array $labels): array
    {
        return [$labels['name'], 'email', 'phone'];
    }

    private function either(string $name): array
    {
        if ($name === '') {
            return ['name'];
        }
        return self::FIELDS;
    }
}

final class SizedCalls
{
    /**
     * @param array<string, 1> $sizes
     * @param array<string, 'a'> $texts
     * @param 1 $tagged
     */
    public function build(array $sizes, array $texts, int $tagged): void
    {
        foreach (array_pad([], 1, $texts['x']) as $paddedLiterally) {
        }
        foreach (array_fill(0, 1, $texts['x']) as $filledLiterally) {
        }
        foreach (array_fill_keys(['a'], $texts['x']) as $filledKeys) {
        }
        foreach (str_getcsv($texts['x'], ',', '"', '') as $csvField) {
        }
        foreach (array_unique([$texts['x']]) as $uniqueLookup) {
        }
        foreach (array_intersect_key(['a' => 1], ['a' => $texts['x']]) as $sharedKey) {
        }
        foreach ([...array_pad([], $sizes['x'], 'a'), 'b'] as $spreadBesides) {
        }
        foreach (array_chunk([1, 2], 2) as $chunkedLiterally) {
        }
        foreach (array_pad([], $sizes['x'], 'a') as $paddedByLookup) {
        }
        foreach (array_pad([], $tagged, 'a') as $paddedByTag) {
        }
        foreach (array_slice([1, 2], $sizes['x']) as $offsetByLookup) {
        }
        foreach (array_slice([1, 2], 0, $sizes['x']) as $lengthByLookup) {
        }
        foreach (array_slice([1, 2], offset: $sizes['x']) as $offsetByName) {
        }
        foreach (array_fill(0, $sizes['x'], 'a') as $filledByLookup) {
        }
        foreach (range(1, $sizes['x']) as $rangedByLookup) {
        }
        foreach (str_split($texts['x']) as $splitLookup) {
        }
        foreach (mb_str_split($texts['x']) as $splitCharacters) {
        }
        foreach (explode(',', $texts['x']) as $explodedLookup) {
        }
        foreach (array_chunk([1, 2], $sizes['x']) as $chunkedByLookup) {
        }
        foreach (array_column([['a' => 1]], $texts['x']) as $columnOfLookup) {
        }
        foreach (array_merge([], array_pad([], $sizes['x'], 'a')) as $mergedPad) {
        }
        foreach ([...array_pad([], $sizes['x'], 'a')] as $spreadPad) {
        }
        foreach (array_intersect_key(['a' => 1], [$texts['x'] => 1]) as $intersectedByKey) {
        }
        foreach (array_diff_key(['b' => 1], [$texts['x'] => 1]) as $besidesKey) {
        }
        foreach (explode($texts['x'], 'a') as $explodedByLookup) {
        }
        foreach (explode(',', 'a', $sizes['x']) as $explodedToLookup) {
        }
        foreach (explode(',', $texts['x'], -1) as $explodedShort) {
        }
        foreach (explode(',', limit: $sizes['x'], string: 'a') as $explodedByName) {
        }
        foreach (explode(',', string: $texts['x']) as $explodedNamed) {
        }
        foreach (explode(',', ...[$texts['x']]) as $explodedSpread) {
        }
        foreach (str_split('ab', $sizes['x']) as $splitByLookup) {
        }
        foreach (array_fill($sizes['x'], 1, 'a') as $filledFromLookup) {
        }
        foreach (array_pad([$sizes['x']], -2, 'a') as $paddedBefore) {
        }
        foreach (array_pad(explode(',', $texts['x'], -1), 2, 'a') as $paddedDoubt) {
        }
        foreach (array_pad(array_pad([], $sizes['x'], 'a'), 0, 'a') as $paddedToNothing) {
        }
        foreach (range(1, 3, $sizes['x']) as $steppedByLookup) {
        }
        $lines = explode("\n", $texts['x']);
        foreach ($lines as $explodedLine) {
        }
        $pieces = preg_split('/,/', 'a');
        if ($pieces === false) {
            return;
        }
        foreach ($pieces as $piece) {
        }
        $limited = preg_split('/,/', 'a', $sizes['x']);
        if ($limited === false) {
            return;
        }
        foreach ($limited as $limitedPiece) {
        }
        $flagged = preg_split('/a/', 'a', -1, $sizes['x']);
        if ($flagged === false) {
            return;
        }
        foreach ($flagged as $flaggedPiece) {
        }
        $dropped = preg_split('/a/', 'a', -1, PREG_SPLIT_NO_EMPTY);
        if ($dropped === false) {
            return;
        }
        foreach ($dropped as $droppedPiece) {
        }
        $spliced = [1, 2];
        array_splice($spliced, $sizes['x']);
        foreach ($spliced as $leftBySplice) {
        }
        $kept = [1, 2];
        array_splice($kept, 1);
        foreach ($kept as $leftByLiteral) {
        }
        $pushed = [];
        array_push($pushed, $texts['x']);
        foreach ($pushed as $pushedLookup) {
        }
    }
}

/** @return non-empty-list<int> */
function helper(): array
{
    return [1];
}

class LateFields
{
    protected const array KINDS = ['name' => 'string'];

    public function loop(): void
    {
        foreach ($this->ownKinds() as $ownKind) {
        }
        foreach ($this->lateKinds() as $lateKind) {
        }
    }

    private function ownKinds(): array
    {
        return array_keys(self::KINDS);
    }

    private function lateKinds(): array
    {
        return array_keys(static::KINDS);
    }
}

final class NoFields extends LateFields
{
    protected const array KINDS = [];
}

final class Joined
{
    private const int SIZE = 25;

    /** @var list<string> */
    private array $documentedNames = [];

    /** @param list<string> $names */
    public function grouped(array $names): void
    {
        $groups = [];
        foreach ($names as $name) {
            $groups[$name][substr($name, 1)][] = $name;
        }
        foreach ($groups as $byInitial) {
            foreach ($byInitial as $rest => $members) {
                foreach ($members as $groupedThrice) {
                    unset($byInitial[$rest][array_search($groupedThrice, $members, true)]);
                }
            }
            foreach ($byInitial as $members) {
                foreach ($members as $emptiedMember) {
                }
            }
        }
    }

    /** @param list<string> $names */
    public function chunkedPairs(array $names): void
    {
        $pairs = [];
        foreach ($names as $name) {
            $pairs[] = [$name, 1];
        }
        foreach (array_chunk($pairs, self::SIZE) as $chunk) {
            foreach ($chunk as $chunkedPair) {
            }
        }
    }

    public function guarded(): void
    {
        if (count($this->documentedNames) < 1) {
            return;
        }
        foreach ($this->documentedNames as $guardedName) {
        }
    }

    public function unguarded(): void
    {
        foreach ($this->documentedNames as $unguardedName) {
        }
    }

    public function merged(string $first, string ...$rest): void
    {
        foreach (array_merge([$first], $rest) as $mergedName) {
        }
        foreach (array_merge([], $rest) as $restName) {
        }
    }

    public function joined(?Settings $settings): void
    {
        foreach (array_keys(['a' => 1] + $this->documentedNames + ($settings?->list() ?? [])) as $joinedKey) {
        }
        foreach (array_keys($this->documentedNames + ($settings?->list() ?? [])) as $openKey) {
        }
    }

    private ?array $undocumentedNames = null;

    /** @var array<string, list<string>> */
    private array $namesByKind = [];

    public function guardedValues(string $kind): void
    {
        if (!empty($this->undocumentedNames)) {
            foreach ($this->undocumentedNames as $guardedNullable) {
            }
        }
        foreach ($this->undocumentedNames ?? [] as $openNullable) {
        }
        $looked = $this->namesByKind[$kind] ?? [];
        if ($looked === []) {
            return;
        }
        foreach ($looked as $guardedLookup) {
        }
        $long = array_filter($this->documentedNames, static fn (string $name): bool => strlen($name) > 9);
        foreach ($long as $filteredName) {
        }
        if (count($long) > 0) {
            foreach ($long as $guardedFilter) {
            }
        }
        foreach ($this->namesByKind as $names) {
            foreach ($names as $openElement) {
            }
            if ($names) {
                foreach ($names as $guardedElement) {
                }
            }
        }
    }

    /** @param array<string, non-empty-list<string>> $documented */
    public function promisedLookup(array $documented, string $kind): void
    {
        $promised = $documented[$kind];
        if ($promised !== null) {
            foreach ($promised as $promisedByDocument) {
            }
        }
    }

    public function guardedInput(array $input, string $text): void
    {
        $given = $input['names'] ?? [];
        if (!is_array($given) || $given === []) {
            return;
        }
        foreach ($given as $guardedInput) {
        }
        if (is_array($input['kinds']) && $input['kinds'] !== []) {
            foreach ($input['kinds'] as $guardedEntry) {
            }
        }
        foreach ((array) $input['kinds'] as $openEntry) {
        }
        preg_match_all('/a+/', $text, $found, PREG_SET_ORDER);
        foreach ($found as $openMatch) {
        }
        if ($found === []) {
            return;
        }
        foreach ($found as $guardedMatch) {
        }
    }

    /** @param array<string, list<string>> $documented */
    public function measured(array $documented, string $kind): void
    {
        $long = array_filter($this->documentedNames, static fn (string $name): bool => strlen($name) > 9);
        if (count($long) < 2) {
            foreach ($long as $fewFiltered) {
            }
            return;
        }
        foreach ($long as $manyFiltered) {
        }
        foreach (array_chunk($long, 10) as $guardedChunk) {
        }
        $kept = array_filter($this->documentedNames, static fn (string $name): bool => strlen($name) > 9);
        if (1 <= count($kept)) {
            foreach ($kept as $flippedSize) {
            }
        }
        foreach (array_chunk($kept, 10) as $openChunk) {
        }
        $looked = $documented[$kind];
        if ($looked !== []) {
            foreach ($looked as $nullIsNoEmptyArray) {
            }
        }
        if (count($looked) > 0) {
            foreach ($looked as $nullHasNoSize) {
            }
        }
    }
}
