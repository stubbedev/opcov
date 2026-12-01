<?php

namespace App\Jobs;

use App\Search\FileIndexStrategy;
use App\Search\IndexContext;

final class FileJob
{
    public function handle(IndexContext $context, array $item): void
    {
        $context->setStrategy(new FileIndexStrategy());
        $context->addDocument($item);
    }
}
