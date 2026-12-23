<?php

namespace App\Actions;

use App\Search\IndexContext;
use App\Search\QdrantIndexStrategy;

abstract class BaseAction
{
    public function __construct(public readonly IndexContext $context)
    {
        $this->context->setStrategy(app()->make(QdrantIndexStrategy::class));
    }
}
