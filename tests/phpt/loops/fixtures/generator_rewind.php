<?php
final class Resolved extends Exception
{
}

function resolve(): int
{
    try {
        throw new Resolved();
    } catch (Resolved $e) {
        return 0;
    }
}

function resolving_chunks(array $ids): Generator
{
    resolve();
    foreach (array_chunk($ids, 2) as $chunk) {
        yield $chunk;
    }
}

function quiet_chunks(array $ids): Generator
{
    foreach (array_chunk($ids, 2) as $chunk) {
        yield $chunk;
    }
}

function each_resolving(array $ids): int
{
    $count = 0;
    foreach (resolving_chunks($ids) as $chunk) {
        $count++;
    }
    return $count;
}

function each_quiet(array $ids): int
{
    $count = 0;
    foreach (quiet_chunks($ids) as $chunk) {
        $count++;
    }
    return $count;
}
