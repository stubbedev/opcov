<?php

namespace App\Jobs;

use App\Search\IndexContext;

final class UnresolvedJob
{
    public function handle(IndexContext $context, array $item): void
    {
        $context->addDocument($item);
    }
}
