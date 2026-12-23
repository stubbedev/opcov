<?php

declare(strict_types=1);

function catches_logic(?Throwable $thrown): int
{
    $finished = 0;
    try {
        if ($thrown !== null) {
            throw $thrown;
        }
        $finished = 1;
    } catch (LogicException) {
    }
    return $finished;
}

function catches_either(Throwable $thrown): int
{
    try {
        throw $thrown;
    } catch (LogicException) {
        return 1;
    } catch (NotLoaded) {
        return 2;
    } catch (RuntimeException) {
        return 3;
    }
}

function walks(iterable $values): int
{
    $count = 0;
    foreach ($values as $_) {
        $count++;
    }
    return $count;
}

function throwing(int $count): Generator
{
    for ($i = 0; $i < $count; $i++) {
        yield $i;
    }
    throw new RuntimeException('iterator');
}

function catching(): Generator
{
    yield 1;
    try {
        throw new LogicException('internal');
    } catch (LogicException) {
    }
    yield 2;
}
