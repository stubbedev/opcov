<?php

declare(strict_types=1);

namespace Fixture\Buckets;

enum Kind: string
{
    case Point = 'point';
    case Range = 'range';
}
