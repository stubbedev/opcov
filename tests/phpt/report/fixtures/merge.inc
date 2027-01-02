<?php
const OPCOV_BUCKETS = ['bootstrap', 'providers', 'class_setup', 'between_tests'];

function opcov_merged(string ...$files): string
{
    $reports = array_map(static fn (string $file): stdClass => json_decode(file_get_contents($file), flags: JSON_THROW_ON_ERROR), $files);
    $subjects = [];
    foreach ($reports as $report) {
        foreach (['schema', 'generator', 'settings', 'paths'] as $member) {
            opcov_same($member, $reports[0]->$member, $report->$member);
        }
        foreach ($report->tests as $subject) {
            $subjects[json_encode($subject)] = $subject;
        }
    }
    uasort($subjects, static fn (string|stdClass $a, string|stdClass $b): int => opcov_subject_order($a) <=> opcov_subject_order($b));
    $position = array_flip(array_keys($subjects));
    $merged = clone $reports[0];
    $merged->tests = array_values($subjects);
    $entries = [];
    foreach ($reports as $report) {
        $indexes = array_map(static fn (string|stdClass $subject): int => $position[json_encode($subject)], $report->tests);
        foreach ($report->files as $path => $entry) {
            $entry = opcov_reindexed($entry, $indexes);
            $entries[$path] = isset($entries[$path]) ? opcov_united_entry($path, $entries[$path], $entry) : $entry;
        }
    }
    ksort($entries, SORT_STRING);
    $merged->files = (object) $entries;
    return json_encode($merged, JSON_THROW_ON_ERROR | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_LINE_TERMINATORS) . "\n";
}

function opcov_subject_order(string|stdClass $subject): array
{
    return is_string($subject) ? [-1, $subject] : [array_search($subject->bucket, OPCOV_BUCKETS, true), $subject->class ?? ''];
}

function opcov_same(string $what, mixed $a, mixed $b): void
{
    if (json_encode($a) !== json_encode($b)) {
        throw new UnexpectedValueException("$what differs: " . json_encode($a) . ' and ' . json_encode($b));
    }
}

function opcov_reindexed(stdClass $entry, array $indexes): stdClass
{
    return opcov_with_hits($entry, $entry, static fn (array $hits): array => opcov_hits(array_map(static fn (int $hit): int => $indexes[$hit], $hits)));
}

function opcov_united_entry(string $path, stdClass $a, stdClass $b): stdClass
{
    $model = static fn (stdClass $entry): stdClass => opcov_with_hits($entry, $entry, static fn (): array => []);
    opcov_same($path, $model($a), $model($b));
    return opcov_with_hits($a, $b, static fn (array $one, array $other): array => opcov_hits([...$one, ...$other]));
}

function opcov_hits(array $hits): array
{
    $hits = array_values(array_unique($hits));
    sort($hits);
    return $hits;
}

function opcov_with_hits(stdClass $entry, stdClass $other, callable $unite): stdClass
{
    $result = unserialize(serialize($entry));
    foreach ($entry->lines as $line => $hits) {
        $result->lines->$line = $unite($hits, $other->lines->$line ?? []);
    }
    foreach ($entry->functions as $key => $function) {
        if (isset($function->paths)) {
            throw new UnexpectedValueException("$key has paths, which are not merged here");
        }
        foreach (['outcomes' => ['hits'], 'loops' => ['zero', 'second']] as $member => $lists) {
            foreach ($function->$member as $at => $part) {
                foreach ($lists as $list) {
                    if ($part->$list !== null) {
                        $result->functions->$key->$member[$at]->$list = $unite($part->$list, $other->functions->$key->$member[$at]->$list ?? []);
                    }
                }
            }
        }
    }
    return $result;
}
