<?php

namespace App\Jobs;

use App\Actions\BuiltAction;
use App\Actions\ExposedAction;
use App\Actions\ReadAction;
use App\Search\IndexContext;

final class ActionJob
{
    public function built(IndexContext $context): BuiltAction
    {
        return new BuiltAction($context);
    }

    public function exposed(ExposedAction $action): void
    {
        $action->context->swap(new \App\Search\FileIndexStrategy(), true);
    }

    public function read(ReadAction $action): string
    {
        return $action->context->describe();
    }

    public function dynamic(mixed $thing, bool $first): mixed
    {
        $name = $first ? 'first' : 'second';

        return $thing->{$name};
    }

    public function iterate(mixed $thing, string $name): int
    {
        $count = 0;
        foreach ($thing->{$name} as $value) {
            $count++;
        }

        return $count;
    }
}
