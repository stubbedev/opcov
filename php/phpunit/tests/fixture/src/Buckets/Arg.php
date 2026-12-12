<?php

declare(strict_types=1);

namespace Fixture\Buckets;

final readonly class Arg
{
    public function __construct(
        public string $name,
    ) {}
}
