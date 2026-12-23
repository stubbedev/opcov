<?php

namespace App\Actions;

use App\Search\IndexContext;

final class ForwardedAction extends BaseAction
{
    public function __construct(IndexContext $context, int $limit = 1)
    {
        parent::__construct($context);
    }

    public function handle(array $item): void
    {
        $this->context->addDocument($item);
    }
}
